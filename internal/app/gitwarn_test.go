package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/gitcommit"
)

// 設計書 25 章: 手動の git 操作の危険を知らせる。

const gitWarnHead = "sigil: 注意: ホストで手動の git 操作をすると"

func (e *testEnv) setHooksPath(v string) {
	e.t.Helper()
	p := filepath.Join(e.proj, ".git", "config")
	if err := os.WriteFile(p, []byte("[core]\n\thooksPath = "+v+"\n"), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) gitWarnRecord() string {
	return filepath.Join(e.home, ".local", "state", "sigil", "gitwarn", filepathKey(e))
}

func filepathKey(e *testEnv) string {
	e.t.Helper()
	w, err := resolveWorkspace(e.d)
	if err != nil {
		e.t.Fatal(err)
	}
	return w.p.Key
}

func (e *testEnv) runFresh(t *testing.T, args ...string) string {
	t.Helper()
	e.stderr.Reset()
	if code := e.run(args...); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	return e.stderr.String()
}

func TestGitWarnOnCreate(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	out := e.runFresh(t)
	if !strings.Contains(out, gitWarnHead) || !strings.Contains(out, "core.hooksPath が作業ツリーの中（.husky/_）") ||
		!strings.Contains(out, "sigil commit で行ってください") {
		t.Errorf("stderr = %s", out)
	}
	if _, err := os.Stat(e.gitWarnRecord()); err != nil {
		t.Errorf("記録がない: %v", err)
	}
	// 承認や演出より前に出す（docker run の前）
	if i, j := strings.Index(out, gitWarnHead), strings.Index(out, "領域"); j >= 0 && i > j {
		t.Errorf("注意が後ろにある: %s", out)
	}
}

func TestGitWarnCleanProjectSaysNothing(t *testing.T) {
	e := newEnv(t)
	if out := e.runFresh(t); strings.Contains(out, "git 操作") {
		t.Errorf("stderr = %s", out)
	}
}

func TestGitWarnExistingOnlyOnChange(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	e.runFresh(t) // 作成時に出して記録する

	e.container("running", curLayout)
	if out := e.runFresh(t); strings.Contains(out, gitWarnHead) {
		t.Errorf("同じなのに出した: %s", out)
	}
	e.setHooksPath(".evil/_")
	if out := e.runFresh(t); !strings.Contains(out, ".evil/_") {
		t.Errorf("変わったのに出さない: %s", out)
	}
	if out := e.runFresh(t); strings.Contains(out, gitWarnHead) {
		t.Errorf("2 回目も出した: %s", out)
	}
	// なくなれば記録を消す。のちにまた見つかれば出す
	e.setHooksPath("/dev/null")
	if out := e.runFresh(t); strings.Contains(out, gitWarnHead) {
		t.Errorf("なくなったのに出した: %s", out)
	}
	if _, err := os.Stat(e.gitWarnRecord()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("記録が残っている: %v", err)
	}
	e.setHooksPath(".evil/_")
	if out := e.runFresh(t); !strings.Contains(out, ".evil/_") {
		t.Errorf("また見つかったのに出さない: %s", out)
	}
}

// 作成時は、前回と同じでも必ず出す。
func TestGitWarnAlwaysOnCreate(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	e.runFresh(t)
	if out := e.runFresh(t); !strings.Contains(out, gitWarnHead) {
		t.Errorf("作成時なのに出さない: %s", out)
	}
}

func TestGitWarnNotInInner(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	e.vars["SIGIL_INNER"] = "1"
	if out := e.runFresh(t); strings.Contains(out, gitWarnHead) {
		t.Errorf("起動し直した側で出した: %s", out)
	}
}

func TestGitWarnNotOnStop(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	e.container("running", curLayout)
	if out := e.runFresh(t, "stop"); strings.Contains(out, gitWarnHead) {
		t.Errorf("stop で出した: %s", out)
	}
}

func TestGitWarnWritableGitEveryTime(t *testing.T) {
	e := newEnv(t)
	e.containerWithLabels("running", curLayout, map[string]string{"sigil.git": "0"})
	for i := range 2 {
		out := e.runFresh(t)
		if !strings.Contains(out, ".git はこのコンテナの作成後にでき、コンテナから書き換えられます") {
			t.Errorf("%d 回目: stderr = %s", i+1, out)
		}
	}
}

func TestGitWarnWritableGitOldContainer(t *testing.T) {
	cases := []struct {
		name   string
		mounts string
		err    error
		want   string
	}{
		{"読み取り専用でマウント済み", `[{"Destination":"/workspace/proj/.git","RW":false}]`, nil, ""},
		{"マウントなし", `[{"Destination":"/workspace/proj","RW":true}]`, nil, "コンテナから書き換えられます"},
		{"読めない", "", errors.New("daemon error"), "コンテナの .git のマウントを確かめられません"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			// sigil.git ラベルより前に作ったコンテナ
			e.containerWithLabels("running", curLayout, map[string]string{"sigil.git": ""})
			e.runner.on("docker container inspect --format {{json .Mounts}}", c.mounts+"\n", c.err)
			out := e.runFresh(t)
			if c.want == "" && strings.Contains(out, gitWarnHead) {
				t.Errorf("出さないはず: %s", out)
			}
			if c.want != "" && !strings.Contains(out, c.want) {
				t.Errorf("stderr = %s", out)
			}
		})
	}
}

// .git のないプロジェクトでは、ラベルが 0 でも何も出さない。
func TestGitWarnNoGitNoWritableWarning(t *testing.T) {
	e := newEnv(t)
	os.Remove(filepath.Join(e.proj, ".git"))
	e.containerWithLabels("running", curLayout, map[string]string{"sigil.git": "0"})
	if out := e.runFresh(t); strings.Contains(out, gitWarnHead) {
		t.Errorf("stderr = %s", out)
	}
}

// 注意を出すために git を呼ばない（24 章・25 章）。
func TestGitWarnDoesNotRunGit(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	e.runFresh(t)
	for _, c := range e.runner.calls {
		if c.name == "git" {
			t.Errorf("git を呼んだ: %v", c.args)
		}
	}
}

// コンテナが決められるパスの改行や ESC で、偽の sigil: の行を作られない。
func TestGitWarnEscapesPath(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.proj, ".git", "config")
	if err := os.WriteFile(p, []byte("[core]\n\thooksPath = \"a\\nsigil: 偽\x1b[2J\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := e.runFresh(t)
	if !strings.Contains(out, "core.hooksPath が作業ツリーの中") {
		t.Fatalf("注意が出ていない: %q", out)
	}
	if strings.Contains(out, "\nsigil: 偽") || strings.Contains(out, "\x1b") {
		t.Errorf("stderr = %q", out)
	}
}

// .git をコンテナが書ける（か確かめられない）ときは、.git の中身を読まず、ほかの注意も出さない（/code-review の指摘）。
func TestGitWarnWritableGitSkipsInspect(t *testing.T) {
	e := newEnv(t)
	e.setHooksPath(".husky/_")
	e.containerWithLabels("running", curLayout, map[string]string{"sigil.git": "0"})
	out := e.runFresh(t)
	if !strings.Contains(out, "コンテナから書き換えられます") || strings.Contains(out, "core.hooksPath") {
		t.Errorf("stderr = %s", out)
	}
}

// sigil commit は、コンテナが書ける .git なら、ホストの git を呼ぶ前に拒否する（25 章、/code-review の指摘）。
func TestCommitRefusesWritableGit(t *testing.T) {
	cases := []struct {
		name   string
		labels map[string]string
		mounts string
		err    error
		want   string
	}{
		{"ラベルが 0", map[string]string{"sigil.git": "0"}, "", nil, "コンテナから書き換えられます"},
		{"古いコンテナで読み取り専用のマウントがない", map[string]string{"sigil.git": ""}, `[{"Destination":"/workspace/proj","RW":true}]`, nil, "コンテナから書き換えられます"},
		{"古いコンテナでマウントを読めない", map[string]string{"sigil.git": ""}, "", errors.New("daemon error"), "マウントを確かめられませんでした"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCommitEnv(t)
			c.write("b.txt", "new\n")
			c.write(gitcommit.MessageFile, "feat: add b\n")
			before := c.head()
			c.containerWithLabels("running", curLayout, tc.labels)
			c.runner.on("docker container inspect --format {{json .Mounts}}", tc.mounts+"\n", tc.err)
			c.cmd.calls = nil
			c.tty = "y\n"
			if code := c.run("commit"); code != 1 {
				t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
			}
			if !strings.Contains(c.stderr.String(), tc.want) {
				t.Errorf("stderr = %s", c.stderr.String())
			}
			if c.head() != before {
				t.Error("コミットした")
			}
			if n := len(c.cmd.find("git", "")); n != 0 {
				t.Errorf("拒否の前に git を %d 回呼んだ", n)
			}
		})
	}
}

// 読み取り専用でマウントしたコンテナ、コンテナがないとき、docker がないときは、今までどおりコミットできる。
func TestCommitAllowsReadOnlyGit(t *testing.T) {
	cases := map[string]func(c *commitEnv){
		"ラベルが 1":     func(c *commitEnv) { c.containerWithLabels("running", curLayout, map[string]string{"sigil.git": "1"}) },
		"コンテナがない":    func(c *commitEnv) {},
		"docker がない": func(c *commitEnv) { c.dockerErr = errors.New("not found") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			c := newCommitEnv(t)
			c.write("b.txt", "new\n")
			c.write(gitcommit.MessageFile, "feat: add b\n")
			setup(c)
			c.tty = "y\n"
			if code := c.run("commit"); code != 0 {
				t.Fatalf("code = %d, stderr = %s", code, c.stderr.String())
			}
		})
	}
}

// 記録を書けない・消せないときも止めない（消せないときは知らせる）。
func TestGitWarnRecordFailureDoesNotStop(t *testing.T) {
	e := newEnv(t)
	// state のフォルダを普通のファイルにして、記録のフォルダを作れなくする
	state := filepath.Join(e.home, ".local", "state", "sigil")
	mustMkdir(t, filepath.Dir(state))
	if err := os.WriteFile(state, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.setHooksPath(".husky/_")
	if out := e.runFresh(t); !strings.Contains(out, gitWarnHead) {
		t.Errorf("stderr = %s", out)
	}
	e.setHooksPath("/dev/null")
	e.container("running", curLayout)
	if out := e.runFresh(t); !strings.Contains(out, "前回の git の注意の記録を消せませんでした") {
		t.Errorf("stderr = %s", out)
	}
}
