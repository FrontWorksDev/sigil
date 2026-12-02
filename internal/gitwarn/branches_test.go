package gitwarn

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// 読めない設定の形（行番号付きのエラーになる）。TestParseConfigErrors の続き。
func TestParseConfigMoreErrors(t *testing.T) {
	cases := map[string]string{
		"セクション名に使えない文字":     "[co!re]\n",
		"サブセクションの前にドット":     "[a.b \"x\"]\n",
		"サブセクションが閉じない":      "[s \"abc\n",
		"サブセクションのあとに ] がない": "[s \"x\"x]\n",
		"サブセクションの \\ で終わる":  "[s \"a\\",
		"値の最後に \\":          "[core]\nk = a\\",
	}
	for name, in := range cases {
		if _, err := parseConfig([]byte(in)); err == nil {
			t.Errorf("%s: エラーにならない", name)
		}
	}
}

// 値のエスケープ \n と \b を、git と同じく文字にする。
func TestParseConfigEscapes(t *testing.T) {
	got, err := parseConfig([]byte("[core]\nk = \"a\\nb\\bc\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []cfgEntry{{Name: "core.k", Value: "a\nb\bc", HasValue: true}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestReadRegular(t *testing.T) {
	dir := t.TempDir()
	// ないもの
	if b, ok, err := readRegular(filepath.Join(dir, "nope"), false, 10); b != nil || ok || err != nil {
		t.Errorf("ない: %v %v %v", b, ok, err)
	}
	// フォルダ
	if _, ok, err := readRegular(dir, true, 10); !ok || !errors.Is(err, errNotRegular) {
		t.Errorf("フォルダ: %v %v", ok, err)
	}
	// 大きすぎる
	big := filepath.Join(dir, "big")
	writeFile(t, big, strings.Repeat("x", 11), 0o644)
	if _, ok, err := readRegular(big, false, 10); !ok || err == nil {
		t.Errorf("大きすぎる: %v %v", ok, err)
	}
	// リンクは follow が偽なら開かない、真ならたどる
	link := filepath.Join(dir, "link")
	if err := os.Symlink(big, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readRegular(link, false, 100); !errors.Is(err, errNotRegular) {
		t.Errorf("リンク（follow なし）: %v", err)
	}
	if b, _, err := readRegular(link, true, 100); err != nil || len(b) != 11 {
		t.Errorf("リンク（follow あり）: %d %v", len(b), err)
	}
	// 読む権限がない
	if os.Getuid() != 0 {
		ro := filepath.Join(dir, "ro")
		writeFile(t, ro, "x", 0o000)
		if _, ok, err := readRegular(ro, false, 10); !ok || readNote(err) != "読む権限がありません" {
			t.Errorf("権限: %v %v", ok, err)
		}
	}
	if readNote(errors.New("x")) != "読めません" {
		t.Error("readNote の既定の文が違う")
	}
}

func TestInspectUnreadableGitfile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root では権限のエラーにならない")
	}
	t.Run(".git が読めない", func(t *testing.T) {
		root, _ := filepath.EvalSymlinks(t.TempDir())
		writeFile(t, filepath.Join(root, ".git"), "gitdir: /x\n", 0o000)
		expect(t, Inspect(Env{Root: root, Home: t.TempDir()}), Finding{Kind: Unknown, Path: filepath.Join(root, ".git"), Note: "読めません"})
	})
	t.Run("commondir が読めない", func(t *testing.T) {
		root, _ := filepath.EvalSymlinks(t.TempDir())
		gd := filepath.Join(t.TempDir(), "gd")
		cf := filepath.Join(gd, "commondir")
		writeFile(t, cf, "../common\n", 0o000)
		writeFile(t, filepath.Join(root, ".git"), "gitdir: "+gd+"\n", 0o644)
		expect(t, Inspect(Env{Root: root, Home: t.TempDir()}), Finding{Kind: Unknown, Path: cf, Note: "読めません"})
	})
}

func TestInspectIndexNotRegular(t *testing.T) {
	f := newFixture(t)
	idx := filepath.Join(f.root, ".git", "index")
	os.Remove(idx)
	if err := os.Mkdir(idx, 0o755); err != nil {
		t.Fatal(err)
	}
	expect(t, f.inspect(t), Finding{Kind: Unknown, Path: idx, Note: "普通のファイルではありません"})
}

func TestInspectSplitIndex(t *testing.T) {
	f := newFixture(t)
	addFiles(t, f.root)
	f.git(t, "update-index", "--split-index")
	got := f.inspect(t)
	if len(got) != 1 || got[0].Kind != Unknown || !strings.Contains(got[0].Note, "split index") {
		t.Errorf("%+v", got)
	}
}

func TestLinesHooksLinkAndUnknownKind(t *testing.T) {
	got := Lines("/r", []Finding{{Kind: HooksLink, Path: "/r/scripts/hooks"}, {Kind: Kind(99), Path: "/r/x"}, {Kind: WritableGit}})
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, ".git/hooks が作業ツリーの中（scripts/hooks）へのリンクです") {
		t.Errorf("%s", joined)
	}
	// 知らない種類は出さない。パスのない注意も出せる
	if len(got) != 4 {
		t.Errorf("%q", got)
	}
	if show("/r", "") != "" {
		t.Error("空のパス")
	}
}

// 1 回の確かめで、同じ「確かめられませんでした」は 1 つにまとめる。
func TestUnknownDedup(t *testing.T) {
	in := &inspector{}
	in.unknown("/a", "n")
	in.unknown("/a", "n")
	in.unknown("/a", "m")
	if len(in.out) != 2 {
		t.Errorf("%+v", in.out)
	}
}
