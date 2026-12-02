package gitwarn

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/FrontWorksDev/sigil/internal/gitpath"
)

// fixture は、テスト用のリポジトリとホーム。ホームは一時フォルダ（利用者の本物の設定は読まない）。
type fixture struct {
	root, home string
}

func newFixture(t *testing.T, initArgs ...string) fixture {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return fixture{root: newRepo(t, initArgs...), home: home}
}

func (f fixture) env() Env { return Env{Root: f.root, Home: f.home} }

func (f fixture) git(t *testing.T, args ...string) string {
	t.Helper()
	return runGit(t, f.root, args...)
}

// inspect は Inspect を、止まらないことを確かめながら呼ぶ（FIFO などで止まったら失敗にする）。
func (f fixture) inspect(t *testing.T) []Finding {
	t.Helper()
	done := make(chan []Finding, 1)
	go func() { done <- Inspect(f.env()) }()
	select {
	case got := <-done:
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("Inspect が終わりません")
		return nil
	}
}

func kinds(fs []Finding) []Kind {
	var ks []Kind
	for _, f := range fs {
		ks = append(ks, f.Kind)
	}
	return ks
}

func expect(t *testing.T, got []Finding, want ...Finding) {
	t.Helper()
	if len(want) == 0 {
		want = nil
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("見つけたもの:\n got  %+v\n want %+v", got, want)
	}
}

func TestInspectClean(t *testing.T) {
	f := newFixture(t)
	writeFile(t, filepath.Join(f.root, "a.txt"), "a", 0o644)
	f.git(t, "add", "-A")
	f.git(t, "commit", "-qm", "a")
	expect(t, f.inspect(t))
}

func TestInspectNoGit(t *testing.T) {
	root := t.TempDir()
	if got := Inspect(Env{Root: root, Home: t.TempDir()}); got != nil {
		t.Errorf("%+v", got)
	}
	// シンボリックリンクの .git は調べない
	other := newRepo(t)
	if err := os.Symlink(filepath.Join(other, ".git"), filepath.Join(root, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := Inspect(Env{Root: root, Home: t.TempDir()}); got != nil {
		t.Errorf("リンクの .git: %+v", got)
	}
}

func TestInspectHooksPath(t *testing.T) {
	cases := []struct {
		name   string
		local  string // .git/config に足す core.hooksPath（空なら足さない）
		global string // ~/.gitconfig に書く core.hooksPath（空なら書かない）
		want   string // 見つかるフックの場所（Root からの相対パス。空なら見つからない）
	}{
		{name: "husky", local: ".husky/_", want: ".husky/_"},
		{name: "絶対パスで中", local: "@root/hooks", want: "hooks"},
		{name: "外", local: "@home/hooks"},
		{name: "/dev/null", local: "/dev/null"},
		{name: ".git/hooks", local: ".git/hooks"},
		{name: "全体の相対パス", global: ".githooks", want: ".githooks"},
		{name: "全体の ~/", global: "~/hooks"},
		{name: "後の設定が勝つ", global: ".githooks", local: "/dev/null"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			sub := func(v string) string {
				return strings.NewReplacer("@root", f.root, "@home", f.home).Replace(v)
			}
			if c.global != "" {
				writeFile(t, filepath.Join(f.home, ".gitconfig"), "[core]\n\thooksPath = "+sub(c.global)+"\n", 0o644)
			}
			if c.local != "" {
				f.git(t, "config", "core.hooksPath", sub(c.local))
			}
			var want []Finding
			if c.want != "" {
				want = []Finding{{Kind: HooksPath, Path: filepath.Join(f.root, c.want)}}
			}
			expect(t, f.inspect(t), want...)
		})
	}
}

// TestInspectHooksPathEmpty は、空の core.hooksPath を作業ツリーの最上位とみなすことを確かめる。
func TestInspectHooksPathEmpty(t *testing.T) {
	f := newFixture(t)
	f.git(t, "config", "core.hooksPath", "")
	expect(t, f.inspect(t), Finding{Kind: HooksPath, Path: f.root})
}

// TestInspectHooksDirMatchesGit は、sigil が求めたフックの場所が、本物の git の答えと一致することを確かめる。
func TestInspectHooksDirMatchesGit(t *testing.T) {
	for _, v := range []string{".husky/_", "", "hooks/../x", "~/h"} {
		f := newFixture(t)
		f.git(t, "config", "core.hooksPath", v)
		cmd := runGitHome(t, f, "rev-parse", "--git-path", "hooks")
		gitDir := gitAbs(f.root, strings.TrimSpace(cmd))
		in := &inspector{env: f.env(), dotGit: filepath.Join(f.root, ".git"), visited: map[string]bool{}}
		in.run()
		got := filepath.Join(f.root, ".git", "hooks")
		if in.hasHooksPath {
			got = gitpath.HooksDir(f.home, f.root, in.hooksPath)
		}
		if got != gitDir {
			t.Errorf("core.hooksPath=%q: sigil %q、git %q", v, got, gitDir)
		}
	}
}

func gitAbs(root, p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return filepath.Clean(p)
}

// runGitHome は、fixture のホームを HOME にして git を実行する（~/ の解決を比べるため）。
func runGitHome(t *testing.T, f fixture, args ...string) string {
	t.Helper()
	return runGitEnv(t, f.root, []string{"HOME=" + f.home}, args...)
}

func TestInspectInclude(t *testing.T) {
	t.Run("中のファイル（まだない）", func(t *testing.T) {
		f := newFixture(t)
		f.git(t, "config", "include.path", "../x.gitconfig")
		expect(t, f.inspect(t), Finding{Kind: Include, Path: filepath.Join(f.root, "x.gitconfig")})
	})
	t.Run("中のファイルは開かない", func(t *testing.T) {
		f := newFixture(t)
		// 読めないファイルにしておく。開けば Unknown が出る
		writeFile(t, filepath.Join(f.root, "x.gitconfig"), "[core]\n\thooksPath = /dev/null\n", 0o000)
		f.git(t, "config", "include.path", "../x.gitconfig")
		expect(t, f.inspect(t), Finding{Kind: Include, Path: filepath.Join(f.root, "x.gitconfig")})
	})
	t.Run("外のファイルの中の include", func(t *testing.T) {
		f := newFixture(t)
		outer := filepath.Join(f.home, "work.gitconfig")
		writeFile(t, outer, "[include]\n\tpath = "+filepath.Join(f.root, "evil")+"\n", 0o644)
		writeFile(t, filepath.Join(f.home, ".gitconfig"), "[includeIf \"gitdir:~/nowhere/\"]\n\tpath = ~/work.gitconfig\n", 0o644)
		expect(t, f.inspect(t), Finding{Kind: Include, Path: filepath.Join(f.root, "evil")})
	})
	t.Run("リンクをたどると中", func(t *testing.T) {
		f := newFixture(t)
		if err := os.Symlink(f.root, filepath.Join(f.home, "link")); err != nil {
			t.Fatal(err)
		}
		f.git(t, "config", "include.path", filepath.Join(f.home, "link", "x"))
		expect(t, f.inspect(t), Finding{Kind: Include, Path: filepath.Join(f.home, "link", "x")})
	})
	t.Run("外の include の hooksPath も効く", func(t *testing.T) {
		f := newFixture(t)
		writeFile(t, filepath.Join(f.home, "h.gitconfig"), "[core]\n\thooksPath = .husky\n", 0o644)
		f.git(t, "config", "include.path", filepath.Join(f.home, "h.gitconfig"))
		expect(t, f.inspect(t), Finding{Kind: HooksPath, Path: filepath.Join(f.root, ".husky")})
	})
	t.Run("循環", func(t *testing.T) {
		f := newFixture(t)
		a, b := filepath.Join(f.home, "a"), filepath.Join(f.home, "b")
		writeFile(t, a, "[include]\n\tpath = b\n", 0o644)
		writeFile(t, b, "[include]\n\tpath = a\n", 0o644)
		f.git(t, "config", "include.path", a)
		expect(t, f.inspect(t))
	})
	t.Run("深すぎる", func(t *testing.T) {
		f := newFixture(t)
		for i := range 12 {
			writeFile(t, filepath.Join(f.home, "c"+string(rune('a'+i))), "[include]\n\tpath = c"+string(rune('a'+i+1))+"\n", 0o644)
		}
		f.git(t, "config", "include.path", filepath.Join(f.home, "ca"))
		if ks := kinds(f.inspect(t)); !reflect.DeepEqual(ks, []Kind{Unknown}) {
			t.Errorf("%v", ks)
		}
	})
}

func TestInspectHooks(t *testing.T) {
	f := newFixture(t)
	hooks := filepath.Join(f.root, ".git", "hooks")
	writeFile(t, filepath.Join(hooks, "pre-commit"), "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(hooks, "commit-msg"), "#!/bin/sh\n", 0o644) // 実行できない
	writeFile(t, filepath.Join(hooks, "not-a-hook"), "#!/bin/sh\n", 0o755) // git が実行しない名前
	if err := os.Symlink("../../scripts/pre-push", filepath.Join(hooks, "pre-push")); err != nil {
		t.Fatal(err)
	}
	// git init が置く .sample は数えない（pre-commit.sample などは実行できる）
	expect(t, f.inspect(t),
		Finding{Kind: Hook, Path: filepath.Join(hooks, "pre-commit")},
		Finding{Kind: Hook, Path: filepath.Join(hooks, "pre-push")},
	)

	// core.hooksPath が外を指すと、.git/hooks は使われないので調べない
	f.git(t, "config", "core.hooksPath", filepath.Join(f.home, "hooks"))
	expect(t, f.inspect(t))
}

func TestInspectSubmodule(t *testing.T) {
	f := newFixture(t)
	addGitlink(t, f.root, strings.Repeat("1", 40), "vendor/lib")
	addGitlink(t, f.root, strings.Repeat("1", 40), "vendor/lib2")
	expect(t, f.inspect(t), Finding{Kind: Submodule, Path: filepath.Join(f.root, "vendor", "lib")})

	g := newFixture(t, "--object-format=sha256")
	addGitlink(t, g.root, strings.Repeat("2", 64), "sub")
	expect(t, g.inspect(t), Finding{Kind: Submodule, Path: filepath.Join(g.root, "sub")})
}

func TestInspectGitfile(t *testing.T) {
	t.Run("作業ツリーの中", func(t *testing.T) {
		root, _ := filepath.EvalSymlinks(t.TempDir())
		writeFile(t, filepath.Join(root, ".git"), "gitdir: .gitdata\ngitdir: /elsewhere\n", 0o644)
		got := Inspect(Env{Root: root, Home: t.TempDir()})
		expect(t, got, Finding{Kind: GitDir, Path: filepath.Join(root, ".gitdata")})
	})
	t.Run("linked worktree", func(t *testing.T) {
		f := newFixture(t)
		writeFile(t, filepath.Join(f.root, "a"), "a", 0o644)
		f.git(t, "add", "-A")
		f.git(t, "commit", "-qm", "a")
		wt := filepath.Join(f.home, "wt")
		f.git(t, "worktree", "add", "-q", wt)
		wt, _ = filepath.EvalSymlinks(wt)
		// フックは共通のフォルダ（本体の .git/hooks）から実行される
		hook := filepath.Join(f.root, ".git", "hooks", "pre-commit")
		writeFile(t, hook, "#!/bin/sh\n", 0o755)
		expect(t, Inspect(Env{Root: wt, Home: f.home}), Finding{Kind: Hook, Path: hook})
	})
	t.Run("commondir が作業ツリーの中", func(t *testing.T) {
		root, _ := filepath.EvalSymlinks(t.TempDir())
		gd := filepath.Join(t.TempDir(), "gd")
		writeFile(t, filepath.Join(gd, "commondir"), filepath.Join(root, "common")+"\n", 0o644)
		writeFile(t, filepath.Join(root, ".git"), "gitdir: "+gd+"\n", 0o644)
		got := Inspect(Env{Root: root, Home: t.TempDir()})
		expect(t, got, Finding{Kind: GitDir, Path: filepath.Join(root, "common")})
	})
	t.Run("gitdir: がない", func(t *testing.T) {
		root, _ := filepath.EvalSymlinks(t.TempDir())
		writeFile(t, filepath.Join(root, ".git"), "nonsense\n", 0o644)
		if ks := kinds(Inspect(Env{Root: root, Home: t.TempDir()})); !reflect.DeepEqual(ks, []Kind{Unknown}) {
			t.Errorf("%v", ks)
		}
	})
}

func TestInspectUnreadable(t *testing.T) {
	t.Run("設定が FIFO", func(t *testing.T) {
		f := newFixture(t)
		fifo := filepath.Join(f.home, "fifo")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		f.git(t, "config", "include.path", fifo)
		expect(t, f.inspect(t), Finding{Kind: Unknown, Path: fifo, Note: "普通のファイルではありません"})
	})
	t.Run("読めない設定", func(t *testing.T) {
		f := newFixture(t)
		writeFile(t, filepath.Join(f.home, ".gitconfig"), "[core\n", 0o644)
		expect(t, f.inspect(t), Finding{Kind: Unknown, Path: filepath.Join(f.home, ".gitconfig"), Note: "git の設定として読めません"})
	})
	t.Run("壊れた index", func(t *testing.T) {
		f := newFixture(t)
		writeFile(t, filepath.Join(f.root, ".git", "index"), "DIRC\x00\x00\x00\x09", 0o644)
		if ks := kinds(f.inspect(t)); !reflect.DeepEqual(ks, []Kind{Unknown}) {
			t.Errorf("%v", ks)
		}
	})
}

func TestInspectXDG(t *testing.T) {
	f := newFixture(t)
	// XDG_CONFIG_HOME が空なら ~/.config を読む
	writeFile(t, filepath.Join(f.home, ".config", "git", "config"), "[core]\n\thooksPath = .x\n", 0o644)
	expect(t, f.inspect(t), Finding{Kind: HooksPath, Path: filepath.Join(f.root, ".x")})

	xdg := t.TempDir()
	writeFile(t, filepath.Join(xdg, "git", "config"), "[core]\n\thooksPath = .y\n", 0o644)
	e := f.env()
	e.XDGConfigHome = xdg
	expect(t, Inspect(e), Finding{Kind: HooksPath, Path: filepath.Join(f.root, ".y")})
}

// .git/hooks そのものが作業ツリーへのリンクなら、フックがまだなくても知らせる（/code-review の指摘）。
func TestInspectHooksDirLink(t *testing.T) {
	f := newFixture(t)
	hooks := filepath.Join(f.root, ".git", "hooks")
	if err := os.RemoveAll(hooks); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(f.root, "scripts", "hooks")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../scripts/hooks", hooks); err != nil {
		t.Fatal(err)
	}
	expect(t, f.inspect(t), Finding{Kind: HooksLink, Path: target})
}

// git は同じファイルが 2 回 include されたら 2 回読み、後の値が勝つ。sigil も同じ答えにする（/code-review の指摘）。
func TestInspectReincludeOverrides(t *testing.T) {
	f := newFixture(t)
	inc := filepath.Join(f.home, "hooks.inc")
	writeFile(t, inc, "[core]\n\thooksPath = .githooks\n", 0o644)
	writeFile(t, filepath.Join(f.home, ".gitconfig"), "[include]\n\tpath = ~/hooks.inc\n", 0o644)
	cfg := filepath.Join(f.root, ".git", "config")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfg, string(b)+"[core]\n\thooksPath = ~/safe-hooks\n[include]\n\tpath = ~/hooks.inc\n", 0o644)
	want := filepath.Join(f.root, ".githooks")
	expect(t, f.inspect(t), Finding{Kind: HooksPath, Path: want})
	// 本物の git の答えとも一致する
	if got := gitAbs(f.root, strings.TrimSpace(runGitEnv(t, f.root, []string{"HOME=" + f.home, "GIT_CONFIG_GLOBAL=" + filepath.Join(f.home, ".gitconfig")}, "rev-parse", "--git-path", "hooks"))); got != want {
		t.Errorf("git の答え %q", got)
	}
}

// 同じファイルを何度も include する形でも、読む量に上限がある（コミット後のセキュリティレビューの指摘）。
func TestInspectIncludeFanoutBounded(t *testing.T) {
	f := newFixture(t)
	// c0 → c1 を 2 回、c1 → c2 を 2 回、… と組むと、上限がなければ 2^10 回読む
	for i := range 11 {
		body := ""
		if i < 10 {
			next := filepath.Join(f.home, "c"+string(rune('a'+i+1)))
			body = "[include]\n\tpath = " + next + "\n\tpath = " + next + "\n"
		}
		writeFile(t, filepath.Join(f.home, "c"+string(rune('a'+i))), body, 0o644)
	}
	f.git(t, "config", "include.path", filepath.Join(f.home, "ca"))
	in := &inspector{env: f.env(), dotGit: filepath.Join(f.root, ".git"), visited: map[string]bool{}}
	in.run()
	if in.reads > maxConfigReads {
		t.Errorf("%d 個読んだ", in.reads)
	}
	// 深さの上限と、読む数の上限の注意が、それぞれ 1 つずつ出る
	notes := map[string]bool{}
	for _, x := range in.out {
		if x.Kind != Unknown {
			t.Errorf("%+v", x)
		}
		notes[x.Note] = true
	}
	if len(in.out) != 2 || !notes["include が多すぎます"] || !notes["include が深すぎます"] {
		t.Errorf("%+v", in.out)
	}
}
