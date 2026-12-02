package gitpath

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWithin(t *testing.T) {
	cases := []struct {
		dir, p string
		want   bool
	}{
		{"/a/src", "/a/src", true},
		{"/a/src", "/a/src/x", true},
		{"/a/src", "/a/srcx", false},
		{"/a/src", "/a", false},
		{"/a/src", "/a/src/../b", false},
	}
	for _, c := range cases {
		if got := Within(c.dir, filepath.Clean(c.p)); got != c.want {
			t.Errorf("Within(%q, %q) = %v、期待は %v", c.dir, c.p, got, c.want)
		}
	}
}

func TestInWorktree(t *testing.T) {
	root := t.TempDir()
	dotGit := filepath.Join(root, ".git")
	outside := t.TempDir()
	if err := os.Mkdir(dotGit, 0o755); err != nil {
		t.Fatal(err)
	}
	// 外に見えて、リンクをたどると作業ツリーの中に入るパス
	link := filepath.Join(outside, "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		p    string
		want bool
	}{
		{"作業ツリーの中", filepath.Join(root, ".husky", "_"), true},
		{"まだないファイル", filepath.Join(root, "nope", "x.gitconfig"), true},
		{"最上位そのもの", root, true},
		{".git の中", filepath.Join(dotGit, "hooks"), false},
		{".git そのもの", dotGit, false},
		{"外", filepath.Join(outside, "x"), false},
		{"リンクをたどると中", filepath.Join(link, "x.gitconfig"), true},
		{"リンクをたどると .git の中", filepath.Join(link, ".git", "hooks"), false},
		{"/dev/null", "/dev/null", false},
	}
	for _, c := range cases {
		if got := InWorktree(root, dotGit, c.p); got != c.want {
			t.Errorf("%s: InWorktree(%q) = %v、期待は %v", c.name, c.p, got, c.want)
		}
	}
}

func TestIncludePath(t *testing.T) {
	cases := []struct {
		home, origin, v, want string
	}{
		{"/h", "/r/.git/config", "../x.gitconfig", "/r/x.gitconfig"},
		{"/h", "/r/.git/config", "/abs/x", "/abs/x"},
		{"/h", "/r/.git/config", "~/x", "/h/x"},
		{"", "/r/.git/config", "~/x", "/r/.git/~/x"},
		// ~user/ は展開しない（相対パスになる）
		{"/h", "/r/.git/config", "~bob/x", "/r/.git/~bob/x"},
	}
	for _, c := range cases {
		if got := IncludePath(c.home, c.origin, c.v); got != c.want {
			t.Errorf("IncludePath(%q, %q, %q) = %q、期待は %q", c.home, c.origin, c.v, got, c.want)
		}
	}
}

func TestHooksDir(t *testing.T) {
	cases := []struct {
		v, want string
	}{
		{".husky/_", "/r/.husky/_"},
		{"", "/r"},
		{"~/hooks", "/h/hooks"},
		{"/dev/null", "/dev/null"},
		{"../hooks", "/hooks"},
	}
	for _, c := range cases {
		if got := HooksDir("/h", "/r", c.v); got != c.want {
			t.Errorf("HooksDir(%q) = %q、期待は %q", c.v, got, c.want)
		}
	}
}

func TestResolve(t *testing.T) {
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	// 存在しない部分は、存在する親を解いてつなぐ
	if got, want := Resolve(filepath.Join(dir, "a", "b")), filepath.Join(real, "a", "b"); got != want {
		t.Errorf("Resolve = %q、期待は %q", got, want)
	}
}

// 相対パスと絶対パスは比べられないので、中ではないとみなす。
func TestWithinRelErr(t *testing.T) {
	if Within("/a", "b") {
		t.Error("相対パスを中とみなした")
	}
}
