package gitwarn

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gitlinkIn は、repo の index を findGitlink で読む。
func gitlinkIn(t *testing.T, repo string, oidLen int) (string, error) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	return findGitlink(bytes.NewReader(b), int64(len(b)), oidLen)
}

// addFiles は、長さの違うパスのファイルをいくつか add する（そろえと前方圧縮を試すため）。
func addFiles(t *testing.T, repo string) {
	for _, p := range []string{"a", "ab/c", "ab/cd", "ab/cde/f.txt", strings.Repeat("longdir/", 40) + "x", "日本語/ファイル"} {
		writeFile(t, filepath.Join(repo, p), p, 0o644)
	}
	runGit(t, repo, "add", "-A")
}

// addGitlink は、サブモジュールを clone せずに、gitlink のエントリーだけを index に足す。
func addGitlink(t *testing.T, repo, oid, path string) {
	runGit(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+oid+","+path)
}

func TestFindGitlinkVersions(t *testing.T) {
	for _, v := range []string{"2", "3", "4"} {
		t.Run("版"+v, func(t *testing.T) {
			repo := newRepo(t)
			addFiles(t, repo)
			// 版 3 は拡張フラグ（intent-to-add）のあるエントリーがあるときに使われる
			writeFile(t, filepath.Join(repo, "ita"), "x", 0o644)
			runGit(t, repo, "add", "-N", "ita")
			runGit(t, repo, "update-index", "--index-version", v)
			if got, err := gitlinkIn(t, repo, 20); err != nil || got != "" {
				t.Fatalf("サブモジュールなし: %q, %v", got, err)
			}
			addGitlink(t, repo, strings.Repeat("1", 40), "zz/sub")
			runGit(t, repo, "update-index", "--index-version", v)
			if got, err := gitlinkIn(t, repo, 20); err != nil || got != "zz/sub" {
				t.Fatalf("サブモジュールあり: %q, %v", got, err)
			}
		})
	}
}

func TestFindGitlinkSHA256(t *testing.T) {
	repo := newRepo(t, "--object-format=sha256")
	addFiles(t, repo)
	addGitlink(t, repo, strings.Repeat("2", 64), "vendor/lib")
	if got, err := gitlinkIn(t, repo, 32); err != nil || got != "vendor/lib" {
		t.Fatalf("%q, %v", got, err)
	}
}

func TestFindGitlinkSplitIndex(t *testing.T) {
	repo := newRepo(t)
	addFiles(t, repo)
	runGit(t, repo, "update-index", "--split-index")
	if _, err := gitlinkIn(t, repo, 20); !errors.Is(err, errSplitIndex) {
		t.Fatalf("split index なのに %v", err)
	}
}

func TestFindGitlinkCorrupt(t *testing.T) {
	repo := newRepo(t)
	addFiles(t, repo)
	good, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	bogusCount := append([]byte{}, good...)
	binary.BigEndian.PutUint32(bogusCount[8:12], 0xffffffff)
	badVersion := append([]byte{}, good...)
	binary.BigEndian.PutUint32(badVersion[4:8], 5)
	cases := map[string][]byte{
		"空":         {},
		"印が違う":      append([]byte("XXXX"), good[4:]...),
		"知らない版":     badVersion,
		"数を偽る":      bogusCount,
		"途中で切れる":    good[:len(good)/2],
		"NUL のないパス": append(append([]byte{}, good[:12+62]...), bytes.Repeat([]byte{'a'}, maxIndexPath+10)...),
	}
	for name, b := range cases {
		var ce corruptError
		if _, err := findGitlink(bytes.NewReader(b), int64(len(b)), 20); !errors.As(err, &ce) {
			t.Errorf("%s: 壊れたものとして扱われない: %v", name, err)
		}
	}
}
