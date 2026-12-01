package app

import (
	"os"
	"path/filepath"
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

// 以下は、run の順序と条件を守るテスト（issue #24 の PR 2 で run を整理したときに足した。それまでテストで
// 守られていなかったもの）。

// build と ls はプロジェクトを特定しない。結界を張れない場所（ホーム）でも動く。
func TestBuildAndLsDoNotResolveProject(t *testing.T) {
	for cmd, want := range map[string]string{"build": "docker build", "ls": "docker ps -a --filter label=sigil.project"} {
		e := newEnv(t)
		e.cwd = e.home
		if code := e.run(cmd); code != 0 {
			t.Errorf("%s: code = %d, stderr = %s", cmd, code, e.stderr.String())
		}
		if len(e.runner.find(want)) == 0 {
			t.Errorf("%s: %s を呼ばない: %v", cmd, want, e.runner.calls)
		}
	}
}

// help と --version は、op run から起動し直された側でも、op の一時フォルダに触れない。
func TestHelpAndVersionLeaveOpTemp(t *testing.T) {
	for _, cmd := range []string{"help", "--version"} {
		dir := t.TempDir()
		e := newEnv(t)
		e.vars["SIGIL_INNER"] = "1"
		e.vars["SIGIL_OP_TMP"] = dir
		if code := e.run(cmd); code != 0 {
			t.Fatalf("%s: code = %d, stderr = %s", cmd, code, e.stderr.String())
		}
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("%s: 一時フォルダを消した: %v", cmd, err)
		}
	}
}

// 改名前の環境変数の注意は、op run から起動し直された側では出さない（起動し直す前に出しているので、二重にしない）。
func TestInnerDoesNotWarnLegacyEnv(t *testing.T) {
	e := newEnv(t)
	e.vars["SIGIL_INNER"] = "1"
	e.vars["DEVBOX_IMAGE"] = "devbox:custom"
	if code := e.run("ls"); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, e.stderr.String())
	}
	if strings.Contains(e.stderr.String(), "DEVBOX_IMAGE") {
		t.Errorf("起動し直された側で注意した: %q", e.stderr.String())
	}
}
