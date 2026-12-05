package app

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/gitcommit"
	"github.com/FrontWorksDev/sigil/internal/project"
)

func TestCommitHooksInContainer(t *testing.T) {
	c := newCommitEnv(t)
	c.hook(".husky/_/pre-commit")
	c.hook(".husky/_/commit-msg")
	c.git("config", "core.hooksPath", ".husky/_")
	c.commitAll("add hooks")
	c.container("running", curLayout)
	c.cmd.hooks["commit-msg"] = func(stdin string, extra []string, stdout, stderr io.Writer) error {
		if stdin != "fix: a\n" {
			t.Errorf("commit-msg の標準入力 = %q", stdin)
		}
		io.WriteString(stdout, "feat: changed\n")
		return nil
	}
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	p := project.New(c.proj)
	prefix := "docker exec -i -w " + p.ContainerPath + " " + p.ContainerName + " sh -c "
	execs := c.dockerExecs()
	if len(execs) != 2 {
		t.Fatalf("docker exec = %v", execs)
	}
	for i, want := range []string{"pre-commit", "commit-msg"} {
		if !strings.HasPrefix(execs[i].String(), prefix) {
			t.Errorf("呼び出し %d = %s", i, execs[i])
		}
		if got := path.Base(execs[i].args[10]); got != want {
			t.Errorf("フック %d = %s, want %s", i, got, want)
		}
	}
	if got := execs[0].args[11:]; strings.Join(got, " ") != ":(top)" {
		t.Errorf("pre-commit の pathspec = %v", got)
	}
	if got := c.body(); got != "feat: changed\n" {
		t.Errorf("銘 = %q", got)
	}
	if _, err := os.Stat(filepath.Join(c.proj, "HOOK_RAN_ON_HOST")); err == nil {
		t.Error("フックがホストで実行された")
	}
	if !strings.Contains(c.stderr.String(), "✔ commit-msg") {
		t.Errorf("試練の結果がない: %s", c.stderr.String())
	}
}

func TestCommitHookFails(t *testing.T) {
	c := newCommitEnv(t)
	c.hook(".git/hooks/pre-commit")
	c.container("running", curLayout)
	c.cmd.hooks["pre-commit"] = func(_ string, _ []string, _, stderr io.Writer) error {
		io.WriteString(stderr, "lint\x1b[31m")
		return errors.New("exit status 1")
	}
	before := c.head()
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	se := c.stderr.String()
	if !strings.Contains(se, "lint^[[31m") || strings.Contains(se, "\x1b") {
		t.Errorf("stderr = %q", se)
	}
	if !strings.Contains(se, "試練に敗れました") {
		t.Errorf("stderr = %s", se)
	}
	if c.head() != before {
		t.Error("コミットされた")
	}
	c.noCommitTree()
	if c.ttyOpened != 0 {
		t.Error("tty を開いた")
	}
}

func TestCommitHooksNeedContainer(t *testing.T) {
	c := newCommitEnv(t)
	c.hook(".git/hooks/pre-commit")
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(c.stderr.String(), "領域が開いていません") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
	c.noCommitTree()
	if len(c.dockerExecs()) != 0 {
		t.Error("docker exec を呼んだ")
	}
}

func TestCommitHooksNeedDocker(t *testing.T) {
	c := newCommitEnv(t)
	c.dockerErr = errors.New("not found")
	c.hook(".git/hooks/pre-commit")
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(c.stderr.String(), "docker が見つかりません") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
	c.noCommitTree()
}

func TestCommitPushHookFails(t *testing.T) {
	c := newCommitEnv(t)
	bare := c.withUpstream()
	old := c.head()
	c.hook(".git/hooks/pre-push")
	c.container("running", curLayout)
	c.cmd.hooks["pre-push"] = func(_ string, _ []string, _, stderr io.Writer) error {
		io.WriteString(stderr, "tests failed")
		return errors.New("exit status 1")
	}
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\ny\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if got := bareHead(t, bare); got != old {
		t.Error("フックが失敗したのに push した")
	}
	if c.head() == old {
		t.Error("コミットが残っていない")
	}
	if se := c.stderr.String(); !strings.Contains(se, "tests failed") || !strings.Contains(se, "コミットは残っています") {
		t.Errorf("stderr = %s", se)
	}
}

// 演出あり（魔法陣を描く）でも、フックの実行と刻印が同じように進むこと。
func TestCommitHooksFancy(t *testing.T) {
	for _, fail := range []bool{false, true} {
		c := newCommitEnv(t)
		c.fancy()
		c.hook(".git/hooks/pre-commit")
		c.hook(".git/hooks/commit-msg")
		c.container("running", curLayout)
		if fail {
			c.cmd.hooks["commit-msg"] = func(_ string, _ []string, _, stderr io.Writer) error {
				io.WriteString(stderr, "bad\x1b[2Jmsg")
				return errors.New("exit status 1")
			}
		}
		c.write("a.txt", "two\n")
		c.write(gitcommit.MessageFile, "fix: a\n")
		c.tty = "y\n"
		code := c.run("commit")
		se := c.stderr.String()
		if fail {
			if code != 1 || !strings.Contains(se, "bad^[[2Jmsg") || strings.Contains(se, "\x1b[2J") {
				t.Errorf("失敗: code = %d, stderr = %q", code, tail(se))
			}
			continue
		}
		if code != 0 {
			t.Fatalf("code = %d, stderr = %s", code, tail(se))
		}
		if got := c.body(); got != "fix: a\n" {
			t.Errorf("銘 = %q", got)
		}
		if !strings.Contains(se, "刻印しました") {
			t.Errorf("stderr = %q", tail(se))
		}
	}
}

// HookExecArgs が拒否したときも、フックの場所は Escape して出す。
func TestHookRunnerOutsideRootEscaped(t *testing.T) {
	root := realTemp(t)
	h := hookRunner{p: project.New(root), r: gitcommit.Repo{Root: root},
		hooks: gitcommit.Hooks{Dir: "/elsewhere/\x1b[31mhooks"}}
	_, err := h.run(io.Discard, gitcommit.PreCommit, nil, "", "コミットしていません")
	var le *loreError
	if !errors.As(err, &le) {
		t.Fatalf("lore ではない: %v", err)
	}
	if strings.Contains(err.Error(), "\x1b") || !strings.Contains(err.Error(), "^[[31m") {
		t.Errorf("err = %q", err)
	}
}

// pre-commit のフックにも、ホストと同じ top / literal の pathspec を渡す。
func TestCommitHookPathspecLiteral(t *testing.T) {
	c := newCommitEnv(t)
	c.hook(".git/hooks/pre-commit")
	c.container("running", curLayout)
	c.write("a[b].txt", "lit\n")
	c.write(gitcommit.MessageFile, "fix: lit\n")
	c.tty = "y\n"
	if code := c.run("commit", "--", "a[b].txt"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	execs := c.dockerExecs()
	if len(execs) != 1 {
		t.Fatalf("docker exec = %v", execs)
	}
	if got := strings.Join(execs[0].args[11:], " "); got != ":(top,literal)a[b].txt" {
		t.Errorf("pre-commit の pathspec = %q", got)
	}
}

// 古い layout のコンテナでは、フックを実行しない。sigil と同じく作り直しを求める。
// 古いコンテナには、共有の sigil-claude などがマウントされたままで、そこからほかのプロジェクトに届くため。
func TestCommitHooksRefuseOldLayout(t *testing.T) {
	c := newCommitEnv(t)
	c.hook(".husky/_/pre-commit")
	c.git("config", "core.hooksPath", ".husky/_")
	c.commitAll("add hooks")
	c.container("running", "3")
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.dockerExecs()) != 0 {
		t.Errorf("古いコンテナでフックを実行した: %v", c.dockerExecs())
	}
	if !strings.Contains(c.stderr.String(), "古い sigil で作られています") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
}

// プロジェクトごとのネットワーク以外にもつながっているコンテナでは、フックを実行しない（26 章）。
func TestCommitHooksRefuseOtherNetwork(t *testing.T) {
	c := newCommitEnv(t)
	c.hook(".husky/_/pre-commit")
	c.git("config", "core.hooksPath", ".husky/_")
	c.commitAll("add hooks")
	c.containerWithLabels("running", curLayout, map[string]string{"networks": "bridge," + c.name() + "-net"})
	c.write("a.txt", "two\n")
	c.write(gitcommit.MessageFile, "fix: a\n")
	c.tty = "y\n"
	if code := c.run("commit"); code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
	}
	if len(c.dockerExecs()) != 0 {
		t.Errorf("フックを実行した: %v", c.dockerExecs())
	}
	if !strings.Contains(c.stderr.String(), "領域の結界が乱れています") {
		t.Errorf("stderr = %s", c.stderr.String())
	}
}
