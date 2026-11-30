package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ---- Task 8: 振り分け、build / ls / help / stop ----

func TestHelpWorksOutsideProjectWithoutDocker(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		e := newEnv(t)
		e.cwd = "/"
		e.dockerErr = os.ErrNotExist
		if code := e.run(arg); code != 0 {
			t.Errorf("%s: code = %d, stderr = %s", arg, code, e.stderr.String())
		}
		if !strings.Contains(e.stdout.String(), "sigil stop") {
			t.Errorf("%s: 使い方が出ない: %q", arg, e.stdout.String())
		}
		if len(e.runner.calls) != 0 {
			t.Errorf("%s: 外部コマンドを呼んだ: %v", arg, e.runner.calls)
		}
	}
}

func TestDockerNotFound(t *testing.T) {
	e := newEnv(t)
	e.dockerErr = os.ErrNotExist
	if code := e.run(); code != 1 {
		t.Errorf("code = %d", code)
	}
	// 1 行目は世界観の言葉、2 行目は普通の言葉での対処（"sigil: " の幅だけ字下げ）
	if got := e.stderr.String(); got != "sigil: 領域を開く術がありません\n       docker が見つかりません。Docker Desktop をインストールしてください\n" {
		t.Errorf("stderr = %q", got)
	}
}

func TestBuildUsesEmbeddedContext(t *testing.T) {
	e := newEnv(t)
	e.cwd = "/"
	var ctxDir string
	e.d.WriteBuildContext = func(dir string) error { ctxDir = dir; return nil }
	if code := e.run("build", "--no-cache"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	builds := e.runner.find("docker build")
	if len(builds) != 1 {
		t.Fatalf("build calls = %v", e.runner.calls)
	}
	want := []string{"build", "--pull", "--build-arg", "USER_UID=501", "--build-arg", "USER_GID=20",
		"--build-arg", "SIGIL_REFRESH=2026-11-25T01:02:03Z", "-t", "sigil:latest", "--no-cache", ctxDir}
	if ctxDir == "" || !reflect.DeepEqual(builds[0].args, want) {
		t.Errorf("argv = %v (ctx %q)", builds[0].args, ctxDir)
	}
	if _, err := os.Stat(ctxDir); !os.IsNotExist(err) {
		t.Errorf("一時フォルダが残っている: %s", ctxDir)
	}
}

// sigil の標準入力を渡すのは docker build だけ（-f - のため）。演出あり・なしの両方で渡す（issue #24）。
func TestBuildPassesStdin(t *testing.T) {
	for _, fancy := range []bool{false, true} {
		e := newEnv(t)
		if fancy {
			e.fancy()
		}
		e.cwd = "/"
		if code := e.run("build"); code != 0 {
			t.Fatalf("fancy=%v: code = %d, stderr = %s", fancy, code, e.stderr.String())
		}
		builds := e.runner.find("docker build")
		if len(builds) != 1 || builds[0].stdin != testStdin {
			t.Errorf("fancy=%v: docker build に標準入力が渡っていない: %v", fancy, builds)
		}
	}
}

// docker build 以外の呼び出し（docker ps / run / volume など、sigil ls）には、sigil の標準入力を渡さない。
// 以前は、信頼できないリポジトリの中で動く git にも端末の入力が渡っていた（issue #24）。
// プロジェクトの特定に git は使わない（.git の場所で決める）。
func TestNoStdinExceptBuild(t *testing.T) {
	e := newEnv(t)
	e.write(".sigil", "env WAKATIME_API_KEY\n")
	e.tty = "y\n"
	if code := e.run(); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	// 停止中のコンテナに入る（docker start）と、sigil stop（docker rm）
	e.container("exited", curLayout)
	if code := e.run(); code != 0 {
		t.Fatalf("start: code = %d, stderr = %s", code, e.stderr.String())
	}
	if code := e.run("stop"); code != 0 {
		t.Fatalf("stop: code = %d, stderr = %s", code, e.stderr.String())
	}
	for _, fancy := range []bool{false, true} {
		if fancy {
			e.fancy()
		}
		if code := e.run("ls"); code != 0 {
			t.Fatalf("ls: code = %d, stderr = %s", code, e.stderr.String())
		}
	}
	seen := map[string]bool{}
	for _, c := range e.runner.calls {
		seen[c.name+" "+c.args[0]] = true
		if c.stdin != nil {
			t.Errorf("標準入力を渡した: %s", c)
		}
	}
	if got := e.runner.find("git"); len(got) != 0 {
		t.Errorf("git を呼んだ: %v", got)
	}
	for _, want := range []string{"docker ps", "docker run", "docker volume", "docker start", "docker rm"} {
		if !seen[want] {
			t.Errorf("%s が呼ばれていない（テストの前提が崩れた）: %v", want, e.runner.calls)
		}
	}
}

func TestBuildWithContextAndImageEnv(t *testing.T) {
	e := newEnv(t)
	e.vars["SIGIL_CONTEXT"] = "/ctx"
	e.vars["SIGIL_IMAGE"] = "sigil:dev-test"
	called := false
	e.d.WriteBuildContext = func(string) error { called = true; return nil }
	if code := e.run("build"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if called {
		t.Error("SIGIL_CONTEXT があるのに埋め込みを書き出した")
	}
	args := e.runner.find("docker build")[0].args
	if args[len(args)-1] != "/ctx" || args[len(args)-2] != "sigil:dev-test" {
		t.Errorf("argv = %v", args)
	}
}

func TestLs(t *testing.T) {
	e := newEnv(t)
	e.cwd = "/"
	if code := e.run("ls"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	got := e.runner.find("docker ps")
	want := []string{"ps", "-a", "--filter", "label=sigil.project",
		"--format", "table {{.Names}}\t{{.Status}}\t{{.Label \"sigil.project\"}}"}
	if len(got) != 1 || !reflect.DeepEqual(got[0].args, want) {
		t.Errorf("calls = %v", e.runner.calls)
	}
}

func TestStopRemovesContainer(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	rms := e.runner.find("docker rm -f sigil-proj-")
	if len(rms) != 1 {
		t.Errorf("rm calls = %v", e.runner.calls)
	}
	if len(e.execs) != 0 {
		t.Errorf("Exec を呼んだ: %v", e.execs)
	}
}

func TestStopMissingContainer(t *testing.T) {
	e := newEnv(t)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if len(e.runner.find("docker rm")) != 0 {
		t.Error("ないコンテナを消そうとした")
	}
	if !strings.Contains(e.stderr.String(), "はありません") {
		t.Errorf("stderr = %q", e.stderr.String())
	}
}

func TestDangerousPathNeverCallsDocker(t *testing.T) {
	for _, args := range [][]string{{"stop"}, {}, {"check"}, {"nvim", "."}} {
		e := newEnv(t)
		e.cwd = e.home
		if code := e.run(args...); code != 1 {
			t.Errorf("%v: code = %d", args, code)
		}
		if got := e.runner.find("docker"); len(got) != 0 {
			t.Errorf("%v: docker を呼んだ: %v", args, got)
		}
		if len(e.execs) != 0 {
			t.Errorf("%v: Exec を呼んだ", args)
		}
		if !strings.HasPrefix(e.stderr.String(), "sigil: ") {
			t.Errorf("stderr = %q", e.stderr.String())
		}
	}
}

// sigil stop はボリュームを消さず、残っていることと消し方を知らせる（設計書 21 章）。
func TestStopKeepsVolumes(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker volume ls", e.name()+"-cache\n", nil)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if len(e.runner.find("docker volume rm")) != 0 {
		t.Error("sigil stop でボリュームを消した")
	}
	if !strings.Contains(e.stderr.String(), "領域の残響は残しています。消すときは sigil purge") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestStopNoVolumesNoHint(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if strings.Contains(e.stderr.String(), "残響") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// コンテナがなくても、ボリュームが残っていれば知らせる。
func TestStopMissingContainerWithVolumes(t *testing.T) {
	e := newEnv(t)
	e.runner.on("docker volume ls", e.name()+"-go\n", nil)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := e.stderr.String()
	if !strings.Contains(out, "はありません") || !strings.Contains(out, "sigil purge") {
		t.Errorf("stderr = %s", out)
	}
}

// ボリュームを確かめられなくても、コンテナは消せているので成功のまま、案内も出さない。
func TestStopVolumeCheckFailureIsQuiet(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker volume ls", "", errors.New("exit status 1"))
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if strings.Contains(e.stderr.String(), "残響") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// ラベルの違うボリュームしかなければ、purge で消せないので案内しない。
func TestStopForeignVolumeNoHint(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker volume ls", e.name()+"-cache\n", nil)
	e.runner.on("docker volume inspect", labelsJSON("/other"), nil)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if strings.Contains(e.stderr.String(), "残響") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

func TestStopRemoveFailure(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.runner.on("docker rm -f", "", errors.New("exit status 1"))
	if code := e.run("stop"); code != 1 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(e.stderr.String(), "領域を解除できませんでした") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}

// XDG_CONFIG_HOME / XDG_STATE_HOME が相対パスなら、カレントディレクトリ（プロジェクトの中）が基準になり、
// コンテナが書き込める場所から全体設定を読んでしまう。XDG の仕様どおり、絶対パスでなければ既定を使う。
func TestRelativeXDGIgnored(t *testing.T) {
	for _, v := range []string{"rel/config", ""} {
		e := newEnv(t)
		e.vars["XDG_CONFIG_HOME"] = v
		e.vars["XDG_STATE_HOME"] = "rel/state"
		e.write("rel/config/sigil/config", "env LEAK\n")
		e.write(filepath.Join(e.home, ".config", "sigil", "config"), "env HOMECFG\n")
		e.vars["LEAK"] = "x"
		e.vars["HOMECFG"] = "y"
		e.cwd = e.proj
		if code := e.run(); code != 0 {
			t.Fatalf("XDG_CONFIG_HOME=%q: code = %d, stderr = %s", v, code, e.stderr.String())
		}
		args := e.runner.find("docker run")[0].args
		if slices.Contains(args, "LEAK") || !slices.Contains(args, "HOMECFG") {
			t.Errorf("XDG_CONFIG_HOME=%q: run = %v", v, args)
		}
	}
}

// Neovim のボリュームだけが残っていても、sigil stop は案内を出す（設計書 23 章）。
func TestStopHintsNvimOnly(t *testing.T) {
	e := newEnv(t)
	e.container("running", curLayout)
	e.volume(e.name()+"-nvim-state", e.proj)
	if code := e.run("stop"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if !strings.Contains(e.stderr.String(), "sigil purge") {
		t.Errorf("stderr = %s", e.stderr.String())
	}
}
