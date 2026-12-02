package gitwarn

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	in := "\xef\xbb\xbf# コメント\n" +
		"[core]\n" +
		"\trepositoryformatversion = 0\n" +
		"\tbare\n" +
		"\tHooksPath = .husky/_ ; 行末のコメント\n" +
		"[include] path = \"../a b.gitconfig\"\n" +
		"[includeIf \"gitdir:~/Work/\"]\n" +
		"\tpath = x\\\n" +
		"y\n" +
		"[Section.Sub]\n" +
		"\tKey = \"a\\\"b\\\\c\\td\" # c\n" +
		"[alias]\n" +
		"\tlg = log --oneline   \"#keep\"  \n" +
		"\tsp = a   b\n" +
		"[s \"q\\\"x\"]\n" +
		"\tk =\n"
	got, err := parseConfig([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []cfgEntry{
		{Name: "core.repositoryformatversion", Value: "0", HasValue: true},
		{Name: "core.bare"},
		{Name: "core.hookspath", Value: ".husky/_", HasValue: true},
		{Name: "include.path", Value: "../a b.gitconfig", HasValue: true},
		{Name: "includeif.gitdir:~/Work/.path", Value: "xy", HasValue: true},
		{Name: "section.sub.key", Value: "a\"b\\c\td", HasValue: true},
		{Name: "alias.lg", Value: "log --oneline   #keep", HasValue: true},
		{Name: "alias.sp", Value: "a   b", HasValue: true},
		{Name: "s.q\"x.k", Value: "", HasValue: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseConfig:\n got  %+v\n want %+v", got, want)
	}
}

func TestParseConfigErrors(t *testing.T) {
	cases := map[string]string{
		"セクションなし":   "key = v\n",
		"] がない":     "[core\nk = v\n",
		"引用符が閉じない":  "[core]\nk = \"abc\n",
		"知らないエスケープ": "[core]\nk = a\\qb\n",
		"= がない":     "[core]\nk v\n",
		"読めない文字":    "[core]\n=v\n",
		"空のセクション":   "[]\n",
		"サブセクションの形": "[core x]\n",
	}
	for name, in := range cases {
		if _, err := parseConfig([]byte(in)); err == nil {
			t.Errorf("%s: エラーにならない", name)
		} else if !strings.Contains(err.Error(), "行目") {
			t.Errorf("%s: 行番号がない: %v", name, err)
		}
	}
}

// TestParseConfigMatchesGit は、同じファイルを本物の git に読ませ、値が一致することを確かめる。
// 書式の解釈が git とずれていないかを見るため（テストの中だけで git を呼ぶ）。
func TestParseConfigMatchesGit(t *testing.T) {
	git := needGit(t)
	in := "[core]\n\tbare\n\tHooksPath = .husky/_ ; c\n" +
		"[include] path = \"../a b.gitconfig\"\n" +
		"[includeIf \"gitdir:~/Work/\"]\n\tpath = x\\\n   y\n" +
		"[Section.Sub]\n\tKey = \"a\\\"b\\\\c\\td\" # c\n" +
		"[alias]\n\tlg = log --oneline   \"#keep\"  \n\tsp = a \t b\n" +
		"[s \"q\\\"x\"]\n\tk =\n"
	f := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(f, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(git, "config", "--file", f, "--list", "-z").Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []cfgEntry
	for _, tok := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		k, v, has := strings.Cut(tok, "\n")
		want = append(want, cfgEntry{Name: k, Value: v, HasValue: has})
	}
	got, err := parseConfig([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("git と違う:\n got  %+v\n git  %+v", got, want)
	}
}

// CRLF のファイルでも、行末の \ による続きを git と同じく読む（/code-review の指摘）。
func TestParseConfigCRLF(t *testing.T) {
	git := needGit(t)
	in := "[alias]\r\n\tx = !foo \\\r\n  bar\r\n[core]\r\n\thooksPath = \"a b\"\r\n"
	got, err := parseConfig([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(f, []byte(in), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(git, "config", "--file", f, "--list", "-z").Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []cfgEntry
	for _, tok := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		k, v, has := strings.Cut(tok, "\n")
		want = append(want, cfgEntry{Name: k, Value: v, HasValue: has})
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("git と違う:\n got  %+v\n git  %+v", got, want)
	}
}
