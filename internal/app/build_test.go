package app

import (
	"os"
	"reflect"
	"testing"
)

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
