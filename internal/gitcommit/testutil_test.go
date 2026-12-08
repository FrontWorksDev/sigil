package gitcommit

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/FrontWorksDev/sigil/internal/runner"
)

// newRepo は、利用者の全体設定に左右されない git リポジトリを作る。
func newRepo(t *testing.T) (string, Git) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git がありません")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := Git{R: runner.Exec{}, Root: root, Env: []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "LC_ALL=C", "LANGUAGE="}}
	run := func(args ...string) {
		t.Helper()
		if _, err := g.Out(nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q", "-b", "main")
	run("config", "user.name", "t")
	run("config", "user.email", "t@example.com")
	run("config", "commit.gpgSign", "false")
	return root, g
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// commitSubmodule は、root の下の rel に入れ子のリポジトリを作り、gitlink として HEAD にコミットする。
func commitSubmodule(t *testing.T, root string, g Git, rel string) {
	t.Helper()
	write(t, root, rel+"/f.txt", "s\n")
	sg := Git{R: runner.Exec{}, Root: filepath.Join(root, rel), Env: g.Env}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.name", "t"}, {"config", "user.email", "t@example.com"},
		{"add", "-A"}, {"commit", "-q", "-m", "s"},
	} {
		if _, err := sg.Out(nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"add", "--", rel}, {"commit", "-q", "-m", "add submodule"}} {
		if _, err := g.Out(nil, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func commitAll(t *testing.T, g Git, msg string) {
	t.Helper()
	if _, err := g.Out(nil, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Out(nil, "commit", "-q", "-m", msg); err != nil {
		t.Fatal(err)
	}
}
