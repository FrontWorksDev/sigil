package ui

import (
	"fmt"
	"io"
	"strings"
	"unicode"
)

// Escape は、端末に出しても画面を操作されないよう、制御文字や見えない書式文字を
// 見える形に直す。Sanitize が取り除くのに対し、こちらは何があったかを残す
// （git の出力やファイル名など、外から来た文字列をそのまま見せたい場面用）。
// 改行とタブは、複数行の出力を壊さないためそのまま残す。
func Escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20:
			// ^@ 〜 ^_
			b.WriteByte('^')
			b.WriteByte(byte(r) + '@')
		case r == 0x7f:
			b.WriteString("^?")
		case unsafeRune(r):
			// C1 や U+202E（向きの上書き）、U+200B（幅ゼロ）など。見た目を偽装できるため明示する
			fmt.Fprintf(&b, "<U+%04X>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// unsafeRune は、端末にそのまま出してはいけない文字かを返す。改行とタブも含む。
// Escape（見える形に直す）と Sanitize（取り除く）の基準をここ 1 か所にし、ずれないようにする
// （以前は Sanitize が C0 / DEL / C1 しか見ず、向きの書式文字でフォルダ名の見た目を偽れた。issue #24）。
// 印字できる空白（U+00A0、U+3000 など）は残す。行や段落の区切り（U+0085、U+2028、U+2029）は、
// 空白の扱いでも改行として働くので、危険な側に入れる。
func unsafeRune(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7f:
		return true
	case !unicode.IsPrint(r) && (!unicode.IsSpace(r) || r == 0x85 || r == 0x2028 || r == 0x2029):
		return true
	}
	return false
}

// EscapeLine は Escape に加えて、改行とタブも見える形にする。
// ファイル名のように 1 行で出すもの用。
func EscapeLine(s string) string {
	return strings.NewReplacer("\n", "^J", "\t", "^I").Replace(Escape(s))
}

type escapeWriter struct{ w io.Writer }

// NewEscapeWriter は、書かれたものに Escape をかけて w に流す Writer を返す。
// ESC は 1 バイトなので、Write ごとに独立して直してよい。
func NewEscapeWriter(w io.Writer) io.Writer { return escapeWriter{w} }

func (e escapeWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(e.w, Escape(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
