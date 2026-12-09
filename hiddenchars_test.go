package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// hiddenRanges は、追跡しているファイルに生のまま書いてはいけない文字（設計書 18 章、issue #28）。
// 双方向の書式文字などがあると、GitHub の差分で行の見た目が並べ替わり、
// 悪意のある変更（Trojan Source）と見分けにくくなる。
// このファイル自身に生の文字を入れないよう、文字ではなく数値で書く
// （Edit / Write でエスケープを書くと、実際の文字になることがあるため）。
var hiddenRanges = [][2]rune{
	{0x061C, 0x061C}, // ARABIC LETTER MARK
	{0x200B, 0x200F}, // ZERO WIDTH SPACE 〜 RIGHT-TO-LEFT MARK
	{0x2028, 0x202E}, // LINE / PARAGRAPH SEPARATOR、LRE 〜 RLO
	{0x2060, 0x2064}, // WORD JOINER 〜 INVISIBLE PLUS
	{0x2066, 0x2069}, // LRI 〜 PDI
	{0xFEFF, 0xFEFF}, // BOM（ZERO WIDTH NO-BREAK SPACE）
}

func isHidden(r rune) bool {
	for _, rg := range hiddenRanges {
		if rg[0] <= r && r <= rg[1] {
			return true
		}
	}
	return false
}

// findHidden は、data の中の見えない文字を「行 U+XXXX」の形で返す。
// 行の中身は返さない（表示すると、その文字が端末で働いてしまうため）。
// 不正な UTF-8 は 1 バイトずつ読み飛ばす。
func findHidden(data []byte) []string {
	var found []string
	line := 1
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		switch {
		case r == '\n':
			line++
		case isHidden(r):
			found = append(found, fmt.Sprintf("%d U+%04X", line, r))
		}
		data = data[size:]
	}
	return found
}

func TestFindHidden(t *testing.T) {
	rlo := string(rune(0x202E))
	bom := string(rune(0xFEFF))
	alm := string(rune(0x061C))
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"なし", "日本語 🎉\tz\n", nil},
		{"エスケープの文字列は対象外", `"\u202e"`, nil},
		{"行の番号", "a\nb" + rlo + "c\n", []string{"2 U+202E"}},
		{"同じ行に複数", bom + "x" + alm, []string{"1 U+FEFF", "1 U+061C"}},
		{"範囲の端", string(rune(0x2060)) + string(rune(0x2064)) + string(rune(0x2069)), []string{"1 U+2060", "1 U+2064", "1 U+2069"}},
		{"範囲の外", string(rune(0x2065)) + string(rune(0x202F)) + string(rune(0x200A)), nil},
		{"不正な UTF-8 のあと", "\xff\xfe" + rlo, []string{"1 U+202E"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := findHidden([]byte(tt.in)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("findHidden = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestNoHiddenCharacters は、追跡しているファイルに見えない文字が生のまま入っていないことを確かめる。
// 追跡していないファイル（.env など）は読まない。
// git が動かないときは確かめられないので、失敗にする。
func TestNoHiddenCharacters(t *testing.T) {
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Fatalf("git ls-files を実行できない: %v", err)
	}
	paths := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(paths) == 0 || paths[0] == "" {
		t.Fatal("git ls-files が何も出さない")
	}
	for _, p := range paths {
		// パスそのものにある見えない文字も、表示の前に %q でエスケープする。
		for _, f := range findHidden([]byte(p)) {
			t.Errorf("%q: ファイル名に見えない文字 (%s)", p, f)
		}
		info, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue // 作業ツリーで消したファイル。読むものがない
		}
		if err != nil {
			t.Errorf("%q: %v", p, err)
			continue
		}
		if !info.Mode().IsRegular() {
			continue // シンボリックリンクのリンク先は読まない
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("%q: %v", p, err)
			continue
		}
		for _, f := range findHidden(data) {
			t.Errorf("%q:%s（エスケープで書く。Go は \"\\u202e\"、Markdown は `\\u202e` の形）", p, f)
		}
	}
}
