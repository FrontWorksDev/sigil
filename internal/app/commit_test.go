package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/gitcommit"
	"github.com/FrontWorksDev/sigil/internal/runner"
)

// ---- sigil commit（issue #13）----

func TestCommitHappyPath(t *testing.T) {
	c := newCommitEnv(t)
	c.write("b.txt", "new\n")
	c.write(gitcommit.MessageFile, "feat: add b\n\nbody line\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	t.Logf("画面:\n%s", c.stderr.String())
	if got := c.body(); got != "feat: add b\n\nbody line\n" {
		t.Errorf("銘 = %q", got)
	}
	if got := c.git("show", "HEAD:b.txt"); got != "new\n" {
		t.Errorf("HEAD:b.txt = %q", got)
	}
	if _, err := os.Stat(c.msgFile()); !os.IsNotExist(err) {
		t.Error(".sigil-commit が残っている")
	}
	if c.ttyOpened != 1 {
		t.Errorf("tty を %d 回開いた", c.ttyOpened)
	}
	se := c.stderr.String()
	for _, want := range []string{"刻印の儀", "b.txt", "刻印しました", "git push -u", "ホストでは hooks を実行していません"} {
		if !strings.Contains(se, want) {
			t.Errorf("標準エラーに %q がない", want)
		}
	}
	if strings.Contains(se, "外界へ解き放つ（push する）") {
		t.Error("upstream がないのに push を聞いた")
	}
	// docker は、.git をコンテナが書けないかを確かめる docker ps だけ（25 章）。フックは実行しない
	if len(c.dockerExecs()) != 0 || len(c.runner.find("docker")) != len(c.runner.find("docker ps")) {
		t.Error("フックがないのに docker を呼んだ")
	}
	if len(c.pages) != 0 {
		t.Error("ページャーを呼んだ")
	}
}

func TestCommitNo(t *testing.T) {
	c := newCommitEnv(t)
	before := c.head()
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "n\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if c.head() != before {
		t.Error("コミットされた")
	}
	if _, err := os.Stat(c.msgFile()); err != nil {
		t.Error(".sigil-commit が消えた")
	}
	if !strings.Contains(c.stderr.String(), "中止しました") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
	c.noCommitTree()
}

func TestCommitNotTerminal(t *testing.T) {
	c := newCommitEnv(t)
	c.isTTY = false
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	c.noCommitTree()
	if c.ttyOpened != 0 {
		t.Error("tty を開いた")
	}
}

func TestCommitWorksWithoutDockerWhenNoHooks(t *testing.T) {
	c := newCommitEnv(t)
	c.dockerErr = errors.New("not found")
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
}

func TestCommitNoMessage(t *testing.T) {
	c := newCommitEnv(t)
	c.write("a.txt", "two\n")
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	se := c.stderr.String()
	if !strings.Contains(se, "sigil: 銘がありません\n") || !strings.Contains(se, ".sigil-commit") {
		t.Errorf("stderr = %s", se)
	}
}

func TestCommitNothing(t *testing.T) {
	c := newCommitEnv(t)
	c.write(gitcommit.MessageFile, "fix: a\n")
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(c.stderr.String(), "sigil: 刻むものがありません\n") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
	if c.ttyOpened != 0 {
		t.Error("tty を開いた")
	}
}

func TestCommitWarnsTrackedMessageFile(t *testing.T) {
	c := newCommitEnv(t)
	c.write(gitcommit.MessageFile, "old\n")
	// .gitignore に入っていても、先に追跡されていた形
	c.git("add", "-f", "--", gitcommit.MessageFile)
	c.commitAll("track message file")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.write("a.txt", "two\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if se := c.stderr.String(); !strings.Contains(se, ".gitignore") || !strings.Contains(se, "削除") {
		t.Errorf("追跡されている注意がない: %s", c.stderr.String())
	}
	if got := c.git("show", "HEAD:"+gitcommit.MessageFile); got != "old\n" {
		t.Errorf("銘のファイルがコミットに入った: %q", got)
	}
}

func TestCommitWorktreeChangedDuringPrompt(t *testing.T) {
	c := newCommitEnv(t)
	c.write("a.txt", "shown\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.beforeAnswer = func() { c.write("a.txt", "tampered\n") }
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if got := c.git("show", "HEAD:a.txt"); got != "shown\n" {
		t.Errorf("HEAD:a.txt = %q", got)
	}
}

func TestCommitRefusals(t *testing.T) {
	cases := map[string]func(c *commitEnv){
		"include.path": func(c *commitEnv) { c.git("config", "include.path", "../inc.cfg") },
		"MERGE_HEAD":   func(c *commitEnv) { c.write(".git/MERGE_HEAD", c.head()+"\n") },
		"gitlink": func(c *commitEnv) {
			sub := gitcommit.Git{R: runner.Exec{}, Root: filepath.Join(c.proj, "sub"), Env: gitIsolation}
			c.write("sub/x.txt", "x\n")
			for _, a := range [][]string{{"init", "-q"}, {"add", "-A"},
				{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "x"}} {
				if _, err := sub.Out(nil, a...); err != nil {
					c.t.Fatal(err)
				}
			}
		},
		"LFS": func(c *commitEnv) {
			c.write(".gitattributes", "*.bin filter=lfs diff=lfs merge=lfs -text\n")
			c.write("a.bin", "data\n")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			c := newCommitEnv(t)
			c.write("a.txt", "two\n")
			c.write(gitcommit.MessageFile, "fix: a\n")
			setup(c)
			c.tty = "y\n"
			if code := c.run("commit"); code != 1 {
				t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
			}
			if c.ttyOpened != 0 {
				t.Error("tty を開いた")
			}
			c.noCommitTree()
			if !strings.HasPrefix(c.stderr.String(), "sigil: 刻印できません\n") {
				t.Errorf("stderr = %s", c.stderr.String())
			}
		})
	}
}

func TestCommitPushFlow(t *testing.T) {
	c := newCommitEnv(t)
	bare := c.withUpstream()
	old := c.head()
	c.hook(".git/hooks/pre-push")
	c.container("running", curLayout)
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	head := c.head()
	if head == old {
		t.Fatal("コミットされていない")
	}
	if got := bareHead(t, bare); got != head {
		t.Errorf("bare の main = %s, want %s", got, head)
	}
	execs := c.dockerExecs()
	if len(execs) != 1 || path.Base(execs[0].args[10]) != "pre-push" {
		t.Fatalf("docker exec = %v", execs)
	}
	if want := "refs/heads/main " + head + " refs/heads/main " + old + "\n"; execs[0].stdin != want {
		t.Errorf("pre-push の標準入力 = %q, want %q", execs[0].stdin, want)
	}
	if got := execs[0].args[11:]; len(got) != 2 || got[0] != "origin" || got[1] != bare {
		t.Errorf("pre-push の引数 = %v", got)
	}
	se := c.stderr.String()
	for _, want := range []string{"push 先の確認", "origin", "1 件"} {
		if !strings.Contains(se, want) {
			t.Errorf("標準エラーに %q がない: %s", want, se)
		}
	}
}

func TestCommitPushDeclined(t *testing.T) {
	c := newCommitEnv(t)
	bare := c.withUpstream()
	old := c.head()
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\nn\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if c.head() == old {
		t.Error("コミットが残っていない")
	}
	if got := bareHead(t, bare); got != old {
		t.Error("断ったのに push した")
	}
}

func TestCommitArgs(t *testing.T) {
	c := newCommitEnv(t)
	c.write("a.txt", "two\n")
	c.write("b.txt", "b\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	if code := c.run("commit", "foo"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(c.stderr.String(), "使い方: sigil commit [-- <path>...]") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
	c.noCommitTree()

	c.tty = "y\n"
	if code := c.run("commit", "--", "a.txt"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if got := c.git("show", "HEAD:a.txt"); got != "two\n" {
		t.Errorf("HEAD:a.txt = %q", got)
	}
	if _, err := c.g.Out(nil, "cat-file", "-e", "HEAD:b.txt"); err == nil {
		t.Error("指定していない b.txt がコミットされた")
	}
}

// Seal が「コミットはできたが、本物の index をそろえられなかった」を返したとき。
// index.lock を置いて、最後の reset だけを失敗させる。
func TestCommitSealedButIndexNotAligned(t *testing.T) {
	c := newCommitEnv(t)
	old := c.head()
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.beforeAnswer = func() { c.write(".git/index.lock", "") }
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if c.head() == old {
		t.Fatal("コミットされていない")
	}
	se := c.stderr.String()
	for _, want := range []string{"刻印しました", "index", "git push -u"} {
		if !strings.Contains(se, want) {
			t.Errorf("標準エラーに %q がない: %s", want, se)
		}
	}
	if strings.Contains(se, "もう一度実行") {
		t.Errorf("やり直しを勧めている: %s", se)
	}
	if _, err := os.Stat(c.msgFile()); !os.IsNotExist(err) {
		t.Error(".sigil-commit が残っている")
	}
}

// -- の後ろのパスは、git と同じく今いるフォルダから。
func TestCommitPathsRelativeToCwd(t *testing.T) {
	c := newCommitEnv(t)
	c.write("sub/a.txt", "sub\n")
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: sub\n")
	c.cwd = filepath.Join(c.proj, "sub")
	c.tty = "y\n"
	if code := c.run("commit", "--", "a.txt"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if got := c.git("show", "HEAD:sub/a.txt"); got != "sub\n" {
		t.Errorf("HEAD:sub/a.txt = %q", got)
	}
	if got := c.git("show", "HEAD:a.txt"); got != "one\n" {
		t.Errorf("最上位の a.txt がコミットされた: %q", got)
	}
	if !strings.Contains(c.stderr.String(), "sub/a.txt") {
		t.Errorf("画面の対象に sub/a.txt がない: %s", c.stderr.String())
	}
}

func TestCommitPathArgsRejected(t *testing.T) {
	for _, arg := range []string{"../../x", ":(top)x", ":!a.txt"} {
		t.Run(arg, func(t *testing.T) {
			c := newCommitEnv(t)
			mustMkdir(t, filepath.Join(c.proj, "sub"))
			c.write("a.txt", "two\n")
			c.write(gitcommit.MessageFile, "fix: a\n")
			c.cwd = filepath.Join(c.proj, "sub")
			c.tty = "y\n"
			if code := c.run("commit", "--", arg); code != 1 {
				t.Fatalf("code = %d", code)
			}
			if !strings.HasPrefix(c.stderr.String(), "sigil: 刻むものを指定できません\n") {
				t.Errorf("stderr = %s", c.stderr.String())
			}
			c.noCommitTree()
			if c.ttyOpened != 0 {
				t.Error("tty を開いた")
			}
		})
	}
}

// push の URL に入った認証情報（全体設定の insteadOf などで入りうる）を、コンテナにも画面にも出さない。
func TestCommitPushURLRedacted(t *testing.T) {
	c := newCommitEnv(t)
	c.git("remote", "add", "origin", "https://user:SECRET@example.invalid/o/r.git")
	c.git("config", "branch.main.remote", "origin")
	c.git("config", "branch.main.merge", "refs/heads/main")
	c.hook(".git/hooks/pre-push")
	c.container("running", curLayout)
	// pre-push を失敗させ、本物の push には進ませない
	c.cmd.hooks["pre-push"] = func(_ string, _ []string, _, _ io.Writer) error { return errors.New("exit status 1") }
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\ny\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	execs := c.dockerExecs()
	if len(execs) != 1 {
		t.Fatalf("docker exec = %v", execs)
	}
	if strings.Contains(execs[0].String(), "SECRET") || strings.Contains(execs[0].String(), "user") {
		t.Errorf("認証情報がフックの引数に出た: %v", execs[0].args[11:])
	}
	if got := execs[0].args[len(execs[0].args)-1]; got != "https://example.invalid/o/r.git" {
		t.Errorf("URL = %q", got)
	}
	if se := c.stderr.String(); strings.Contains(se, "SECRET") || !strings.Contains(se, "https://example.invalid/o/r.git") {
		t.Errorf("stderr = %s", se)
	}
}

// 確認のあいだに別の場所でコミットされたら、刻印しない。説明は 1 つにまとめる。
func TestCommitBranchMovedDuringPrompt(t *testing.T) {
	c := newCommitEnv(t)
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.beforeAnswer = func() { c.git("commit", "-q", "--allow-empty", "-m", "elsewhere") }
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	se := c.stderr.String()
	if !strings.Contains(se, "sigil: 刻印は果たされませんでした\n") || strings.Contains(se, "））") {
		t.Errorf("stderr = %s", se)
	}
	if strings.Count(se, "コミットしていません")+strings.Count(se, "刻印されたようです") != 1 {
		t.Errorf("説明が重なっている: %s", se)
	}
	if _, err := os.Stat(c.msgFile()); err != nil {
		t.Error(".sigil-commit が消えた")
	}
}

// HEAD にサブモジュールがあると、git add がその中で git を動かし、コンテナが書ける入れ子の設定の
// filter をホストで実行してしまう。tty を開く前に拒否し、filter は一度も動かない。
func TestCommitRefusesExistingSubmodule(t *testing.T) {
	c := newCommitEnv(t)
	sub := gitcommit.Git{R: runner.Exec{}, Root: filepath.Join(c.proj, "sub"), Env: gitIsolation}
	c.write("sub/f.txt", "s\n")
	for _, a := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "s"}} {
		if _, err := sub.Out(nil, a...); err != nil {
			t.Fatal(err)
		}
	}
	c.git("add", "--", "sub")
	c.git("commit", "-q", "-m", "add submodule")

	// コンテナがしうる細工: 入れ子の設定に filter を置き、サブモジュールの中を変える
	marker := filepath.Join(realTemp(t), "PWNED")
	if _, err := sub.Out(nil, "config", "filter.evil.clean", "sh -c 'touch "+marker+"; cat'"); err != nil {
		t.Fatal(err)
	}
	c.write("sub/.gitattributes", "* filter=evil\n")
	// 大きさを変えない書き換え。git は中身を確かめるために、ファイルを filter に通す。
	c.write("sub/f.txt", "x\n")
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if c.ttyOpened != 0 {
		t.Error("tty を開いた")
	}
	c.noCommitTree()
	if n := len(c.cmd.find("git", " add ")); n != 0 {
		t.Errorf("git add を %d 回呼んだ", n)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("入れ子の設定の filter がホストで実行された")
	}
	if se := c.stderr.String(); !strings.Contains(se, "サブモジュール（gitlink）") || !strings.Contains(se, "sub") {
		t.Errorf("stderr = %s", se)
	}

	// 対照: Inspect を飛ばして TakeSnapshot（SafeConfig 付きの add）に進むと filter が動く。
	// 細工が有効で、拒否がなければ実行されていたことの証明。
	r := gitcommit.Repo{Root: c.proj, GitDir: filepath.Join(c.proj, ".git"), Branch: "refs/heads/main", Head: c.head()}
	s, _ := gitcommit.TakeSnapshot(c.g, r, nil)
	s.Cleanup()
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("対照で filter が動いていません: %v", err)
	}
}

// -- の後ろのパスは glob ではなく、そのままの名前。画面にも magic を付けずに出す。
func TestCommitPathLiteral(t *testing.T) {
	c := newCommitEnv(t)
	c.write("a[b].txt", "lit\n")
	c.write("ab.txt", "glob\n")
	c.write(gitcommit.MessageFile, "fix: lit\n")
	c.tty = "y\n"
	if code := c.run("commit", "--", "a[b].txt"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if got := c.git("show", "HEAD:a[b].txt"); got != "lit\n" {
		t.Errorf("HEAD:a[b].txt = %q", got)
	}
	if _, err := c.g.Out(nil, "cat-file", "-e", "HEAD:ab.txt"); err == nil {
		t.Error("指定していない ab.txt がコミットされた")
	}
	se := c.stderr.String()
	if !strings.Contains(se, "a[b].txt") || strings.Contains(se, ":(top") {
		t.Errorf("stderr = %s", se)
	}
}

// push するのは刻印したコミット。pre-push のあいだに HEAD が動いても、そのコミットは送らない。
func TestCommitPushesSealedCommit(t *testing.T) {
	c := newCommitEnv(t)
	bare := c.withUpstream()
	c.hook(".git/hooks/pre-push")
	c.container("running", curLayout)
	var sealed string
	c.cmd.hooks["pre-push"] = func(stdin string, _ []string, _, _ io.Writer) error {
		sealed = c.head()
		// 利用者がホストで別のコミットを足した
		c.git("commit", "-q", "--allow-empty", "-m", "later")
		return nil
	}
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\ny\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if sealed == "" || sealed == c.head() {
		t.Fatalf("sealed = %q, head = %q", sealed, c.head())
	}
	if got := bareHead(t, bare); got != sealed {
		t.Errorf("bare の main = %s, want %s（刻印したコミット）", got, sealed)
	}
	push := c.cmd.find("git", " push ")
	if len(push) != 1 || !strings.Contains(push[0].String(), "--recurse-submodules=no") ||
		!strings.Contains(push[0].String(), sealed+":refs/heads/main") {
		t.Errorf("push = %v", push)
	}
}

// .sigil-commit を .gitignore に入れていても（勧めている形）、フックありで最後まで刻印でき、
// 銘のファイルは消え、コミットに入らない。入れ忘れていても同じ。
func TestCommitMessageFileIgnoredOrNot(t *testing.T) {
	for _, ignore := range []bool{true, false} {
		t.Run(fmt.Sprintf("ignore=%v", ignore), func(t *testing.T) {
			c := newCommitEnvWith(t, ignore)
			c.hook(".git/hooks/pre-commit")
			c.container("running", curLayout)
			c.write("b.txt", "b\n")
			c.write(gitcommit.MessageFile, "feat: b\n")
			c.tty = "y\n"
			if code := c.run("commit"); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
			}
			if _, err := os.Stat(c.msgFile()); !os.IsNotExist(err) {
				t.Error(".sigil-commit が残っている")
			}
			if got := c.git("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(got, gitcommit.MessageFile) {
				t.Errorf("銘のファイルがコミットに入った: %q", got)
			}
			if got := c.body(); got != "feat: b\n" {
				t.Errorf("銘 = %q", got)
			}
			// フックには除外の指定を渡さない（.gitignore 済みのファイルを名指しすると git add が失敗するため）
			if got := strings.Join(c.dockerExecs()[0].args[11:], " "); got != ":(top)" {
				t.Errorf("pre-commit の pathspec = %q", got)
			}
		})
	}
}

// 銘のファイルそのものを -- で指定したら、わかる言葉で断る。
func TestCommitArgsRejectsMessageFile(t *testing.T) {
	for _, arg := range []string{".sigil-commit", "./.sigil-commit", "sub/../.sigil-commit", ".SIGIL-COMMIT"} {
		t.Run(arg, func(t *testing.T) {
			c := newCommitEnv(t)
			c.write("a.txt", "two\n")
			c.write(gitcommit.MessageFile, "fix: a\n")
			c.tty = "y\n"
			if code := c.run("commit", "--", arg); code != 1 {
				t.Fatalf("code = %d", code)
			}
			se := c.stderr.String()
			if !strings.HasPrefix(se, "sigil: 刻むものを指定できません\n") || !strings.Contains(se, "銘のファイル") {
				t.Errorf("stderr = %s", se)
			}
			c.noCommitTree()
		})
	}
}

// commit の説明は次の行に回し、ほかの行と説明の桁をそろえる。
func TestUsageCommitAligned(t *testing.T) {
	col := strings.Index(usage, "プロジェクトのコンテナに入る")
	start := strings.LastIndex(usage[:col], "\n") + 1
	want := "  sigil commit [-- <path>...]\n" + strings.Repeat(" ", len(usage[start:col])) + "コンテナで用意した銘で"
	if !strings.Contains(usage, want) {
		t.Errorf("usage の commit の行がそろっていない:\n%s", usage)
	}
}
