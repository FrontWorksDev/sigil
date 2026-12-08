package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/gitcommit"
	"github.com/FrontWorksDev/sigil/internal/runner"
)

// gitIsolation は、利用者の全体設定を読まず、git の言葉を英語にそろえるための環境変数
// （テストは git の英語の文を見ることがあるので、開発者の言語の設定に左右されないように）。
var gitIsolation = []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C", "LANGUAGE="}

type cmdCall struct {
	name  string
	args  []string
	stdin string
}

func (c cmdCall) String() string { return c.name + " " + strings.Join(c.args, " ") }

// hookFunc は、コンテナでのフックの実行の偽物。extra は位置引数のうちフックのパスより後ろ。
type hookFunc func(stdin string, extra []string, stdout, stderr io.Writer) error

// cmdFake は sigil commit のテストの Deps.Runner。git は本物を（全体設定から切り離して）実行し、
// フックの docker exec と delta は記録して、決めた応答を返す。それ以外（docker ps など）は
// newEnv の偽物（fakeRunner）に回す。
type cmdFake struct {
	calls                 []cmdCall
	hooks                 map[string]hookFunc
	deltaEnvEmptyFeatures bool                                       // delta の Env に DELTA_FEATURES=（空）があったか
	delta                 func(stdin string, stdout io.Writer) error // delta の偽物（nil なら呼ばれたらエラー）
	rest                  *fakeRunner                                // git・delta・フック以外の呼び出しの行き先
}

func (f *cmdFake) Run(name string, args []string, o runner.Opts) error {
	c := cmdCall{name: name, args: append([]string(nil), args...)}
	if name == "git" {
		f.calls = append(f.calls, c)
		o.Env = append(append([]string(nil), gitIsolation...), o.Env...)
		return runner.Exec{}.Run(name, args, o)
	}
	if name == "docker" && (len(args) < 11 || args[0] != "exec") {
		return f.rest.Run(name, args, o)
	}
	if o.Stdin != nil {
		b, _ := io.ReadAll(o.Stdin)
		c.stdin = string(b)
	}
	f.calls = append(f.calls, c)
	if path.Base(name) == "delta" {
		if f.delta == nil {
			return errors.New("delta の応答が決まっていない")
		}
		for _, kv := range o.Env {
			if kv == "DELTA_FEATURES=" {
				f.deltaEnvEmptyFeatures = true
			}
		}
		return f.delta(c.stdin, o.Stdout)
	}
	// exec -i -w <path> <name> sh -c <script> sh <mode> <hook> <extra...>
	if name != "docker" || len(args) < 11 || args[0] != "exec" {
		return fmt.Errorf("想定外の呼び出し: %s", c)
	}
	mode, hook := args[9], path.Base(args[10])
	if h := f.hooks[hook]; h != nil {
		return h(c.stdin, args[11:], o.Stdout, o.Stderr)
	}
	if mode == "msg" {
		// 何もしないフック: 銘をそのまま返す
		io.WriteString(o.Stdout, c.stdin)
	}
	return nil
}

func (f *cmdFake) find(name, sub string) []cmdCall {
	var out []cmdCall
	for _, c := range f.calls {
		if c.name == name && strings.Contains(c.String(), sub) {
			out = append(out, c)
		}
	}
	return out
}

// ttyReader は、最初の Read の前に before を呼ぶ（画面を出したあと、答える前の出来事を作るため）。
type ttyReader struct {
	r      io.Reader
	before func()
	done   bool
}

func (t *ttyReader) Read(p []byte) (int, error) {
	if !t.done {
		t.done = true
		if t.before != nil {
			t.before()
		}
	}
	return t.r.Read(p)
}

type commitEnv struct {
	*testEnv
	cmd          *cmdFake
	g            gitcommit.Git
	pages        []string
	beforeAnswer func()
}

// newCommitEnv は、newEnv のプロジェクトに本物の git リポジトリを作り、a.txt を 1 回コミットする。
// README の勧めどおり、.sigil-commit を .gitignore に入れた形にする（現実の使い方）。
func newCommitEnv(t *testing.T) *commitEnv {
	t.Helper()
	return newCommitEnvWith(t, true)
}

// newCommitEnvWith は ignore が false なら .gitignore を置かない（入れ忘れた利用者の形）。
func newCommitEnvWith(t *testing.T, ignore bool) *commitEnv {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git がありません")
	}
	e := newEnv(t)
	e.isTTY = true
	c := &commitEnv{testEnv: e, cmd: &cmdFake{hooks: map[string]hookFunc{}, rest: e.runner}}
	c.g = gitcommit.Git{R: runner.Exec{}, Root: e.proj, Env: gitIsolation}
	e.d.Runner = c.cmd
	e.d.Pager = func(s string) error { c.pages = append(c.pages, s); return nil }
	e.d.OpenTTY = func() (io.ReadCloser, error) {
		e.ttyOpened++
		if e.ttyErr != nil {
			return nil, e.ttyErr
		}
		return io.NopCloser(&ttyReader{r: strings.NewReader(e.tty), before: c.beforeAnswer}), nil
	}
	c.git("init", "-q", "-b", "main")
	c.git("config", "user.name", "t")
	c.git("config", "user.email", "t@example.com")
	c.git("config", "commit.gpgSign", "false")
	e.write("a.txt", "one\n")
	if ignore {
		e.write(".gitignore", gitcommit.MessageFile+"\n")
	}
	c.commitAll("init")
	return c
}

func (c *commitEnv) git(args ...string) string {
	c.t.Helper()
	out, err := c.g.Out(nil, args...)
	if err != nil {
		c.t.Fatal(err)
	}
	return out
}

func (c *commitEnv) commitAll(msg string) {
	c.t.Helper()
	c.git("add", "-A")
	c.git("commit", "-q", "-m", msg)
}

func (c *commitEnv) head() string { return strings.TrimSpace(c.git("rev-parse", "HEAD")) }

// body は HEAD の銘（commit オブジェクトの本文そのもの）。
func (c *commitEnv) body() string {
	_, b, _ := strings.Cut(c.git("cat-file", "commit", "HEAD"), "\n\n")
	return b
}

func (c *commitEnv) msgFile() string { return filepath.Join(c.proj, gitcommit.MessageFile) }

func (c *commitEnv) noCommitTree() {
	c.t.Helper()
	if n := len(c.cmd.find("git", "commit-tree")); n != 0 {
		c.t.Errorf("commit-tree を %d 回呼んだ", n)
	}
}

// hook は、実行できるフックのファイルを置く（中身はホストで実行されたら印を作るスクリプト）。
func (c *commitEnv) hook(rel string) {
	c.t.Helper()
	p := c.write(rel, "#!/bin/sh\ntouch \"$PWD/HOOK_RAN_ON_HOST\"\n")
	if err := os.Chmod(p, 0o755); err != nil {
		c.t.Fatal(err)
	}
}

func (c *commitEnv) dockerExecs() []cmdCall { return c.cmd.find("docker", "exec ") }

// withUpstream は、bare リポジトリを origin にして main を push し、upstream を張る。
func (c *commitEnv) withUpstream() string {
	c.t.Helper()
	bare := filepath.Join(realTemp(c.t), "remote.git")
	if _, err := (gitcommit.Git{R: runner.Exec{}, Root: c.proj, Env: gitIsolation}).Out(nil, "init", "-q", "--bare", bare); err != nil {
		c.t.Fatal(err)
	}
	c.git("remote", "add", "origin", bare)
	c.git("push", "-q", "-u", "origin", "main")
	return bare
}

func bareHead(t *testing.T, bare string) string {
	t.Helper()
	g := gitcommit.Git{R: runner.Exec{}, Root: bare, Env: gitIsolation}
	out, err := g.Out(nil, "rev-parse", "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}
