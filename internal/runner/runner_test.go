package runner

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestExecStdinNil は、Stdin が nil のとき、子に sigil の標準入力をつながないことを確かめる。
// テストの標準入力を、読めば分かる内容のパイプに差し替えて、子が何も読まないことを見る。
func TestExecStdinNil(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := w.WriteString("leaked\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = old }()

	var out bytes.Buffer
	if err := (Exec{}).Run("/bin/cat", nil, Opts{Stdout: &out}); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("Stdin が nil なのに、子が標準入力を読んだ: %q", out.String())
	}
}

func TestExecStdinGiven(t *testing.T) {
	var out bytes.Buffer
	if err := (Exec{}).Run("/bin/cat", nil, Opts{Stdin: strings.NewReader("hello"), Stdout: &out}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "hello" {
		t.Errorf("got %q", out.String())
	}
}

// TestExecEnvLaterWins は、Env が sigil 自身の環境の後ろに足され、同じ名前なら Env が勝つことを確かめる。
// docker run -e NAME が、キーチェーンから読んだ値（Env）を読むため。
func TestExecEnvLaterWins(t *testing.T) {
	t.Setenv("SIGIL_TEST_RUNNER", "sigil")
	t.Setenv("SIGIL_TEST_RUNNER_KEEP", "kept")
	var out bytes.Buffer
	if err := (Exec{}).Run("/usr/bin/env", nil, Opts{Env: []string{"SIGIL_TEST_RUNNER=given"}, Stdout: &out}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out.String(), "\n")
	var got []string
	for _, l := range lines {
		if strings.HasPrefix(l, "SIGIL_TEST_RUNNER=") {
			got = append(got, l)
		}
	}
	if len(got) != 1 || got[0] != "SIGIL_TEST_RUNNER=given" {
		t.Errorf("SIGIL_TEST_RUNNER: got %v, want [SIGIL_TEST_RUNNER=given]", got)
	}
	if !strings.Contains(out.String(), "SIGIL_TEST_RUNNER_KEEP=kept\n") {
		t.Error("sigil の環境が引き継がれていない")
	}
}

// 失敗したときのエラーに、Env で渡した値（シークレット）を載せない。
// 呼ぶ側はエラーをそのまま利用者に見せることがある。
func TestExecErrorHasNoEnv(t *testing.T) {
	for _, name := range []string{"/bin/sh", "/nonexistent/sigil-test"} {
		err := (Exec{}).Run(name, []string{"-c", "exit 1"}, Opts{Env: []string{"SIGIL_TEST_SECRET=s3cr3t"}})
		if err == nil {
			t.Fatalf("%s: エラーになるはず", name)
		}
		if strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("%s: エラーに値がある: %v", name, err)
		}
	}
}

func TestExecNilWritersAndExitCode(t *testing.T) {
	err := (Exec{}).Run("/bin/sh", []string{"-c", "echo out; echo err >&2; exit 3"}, Opts{})
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 3 {
		t.Errorf("終了コード 3 のエラーになるはず: %v", err)
	}
}
