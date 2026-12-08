package gitcommit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafePath(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "proj")
	outside := filepath.Join(base, "tools", "bin")
	for _, d := range []string{filepath.Join(root, "node_modules", ".bin"), outside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// プロジェクトの中を指すリンク（絶対パスに見えても、解くと中）
	link := filepath.Join(base, "link-bin")
	if err := os.Symlink(filepath.Join(root, "node_modules", ".bin"), link); err != nil {
		t.Fatal(err)
	}
	in := strings.Join([]string{
		"",                  // 空の項目（git の作業フォルダ＝root を指す）
		".",                 // 相対
		"node_modules/.bin", // 相対
		"/usr/bin",          // 残す
		root,                // root そのもの
		filepath.Join(root, "node_modules", ".bin"), // root の中
		strings.ToUpper(root[:2]) + root[2:] + "/x", // 大文字と小文字だけ違う root の中
		link,       // リンクを解くと root の中
		outside,    // 残す
		root + "x", // 名前が root で始まるだけの外（残す）
		"/bin",     // 残す
	}, ":")
	got := SafePath(in, root)
	want := strings.Join([]string{"/usr/bin", outside, root + "x", "/bin"}, ":")
	if got != want {
		t.Errorf("SafePath =\n%q\nwant\n%q", got, want)
	}
}

func TestSafePathEmpty(t *testing.T) {
	if got := SafePath("", "/p"); got != "" {
		t.Errorf("SafePath(\"\") = %q", got)
	}
	if got := SafePath("::.", "/p"); got != "" {
		t.Errorf("SafePath(\"::.\") = %q", got)
	}
}
