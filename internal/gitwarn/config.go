package gitwarn

import (
	"bytes"
	"fmt"
	"strings"
)

// cfgEntry は、git の設定ファイルの 1 つの値。
// Name は "<section>.<key>" か "<section>.<subsection>.<key>"。section と key は小文字にそろえ、
// subsection は git と同じく大文字小文字をそのまま残す（古い形の [section.sub] だけは小文字）。
type cfgEntry struct {
	Name  string
	Value string
	// HasValue は "=" があったか。"key" だけの行（真偽値の真）では偽。
	HasValue bool
}

// parseConfig は git の設定ファイルを読む（設計書 25 章「設定の読み方」）。
// 調べたいのは一部のキーだけだが、行の続きや引用符を正しく扱わないと、ほかのキーの値の中の文字を
// キーと取り違えるので、書式はすべて git に合わせて読む。読めない行があればエラーにする
// （呼ぶ側は、分からないものとして注意を出す）。
func parseConfig(data []byte) ([]cfgEntry, error) {
	// git は先頭の UTF-8 の BOM を読み飛ばす
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	p := &cfgParser{s: data, line: 1}
	return p.parse()
}

type cfgParser struct {
	s       []byte
	i       int
	line    int
	section string // "core"、"includeif.gitdir:~/x/" など。Name の前半
	out     []cfgEntry
}

func (p *cfgParser) errorf(format string, a ...any) error {
	return fmt.Errorf("%d 行目: %s", p.line, fmt.Sprintf(format, a...))
}

func (p *cfgParser) peek() (byte, bool) {
	if p.i >= len(p.s) {
		return 0, false
	}
	return p.s[p.i], true
}

func (p *cfgParser) next() (byte, bool) {
	c, ok := p.peek()
	if ok {
		p.i++
		// git と同じく、\r\n は \n として読む（行末の \ による続きが、CRLF のファイルでも効くように）
		if c == '\r' && p.i < len(p.s) && p.s[p.i] == '\n' {
			p.i++
			c = '\n'
		}
		if c == '\n' {
			p.line++
		}
	}
	return c, ok
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\v' || c == '\f' }

func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func isKeyChar(c byte) bool { return isAlpha(c) || (c >= '0' && c <= '9') || c == '-' }

func lower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func (p *cfgParser) skipSpace() {
	for {
		c, ok := p.peek()
		if !ok || !isSpace(c) {
			return
		}
		p.i++
	}
}

// skipComment は、行末（改行の手前）まで読み飛ばす。
func (p *cfgParser) skipComment() {
	for {
		c, ok := p.peek()
		if !ok || c == '\n' {
			return
		}
		p.i++
	}
}

func (p *cfgParser) parse() ([]cfgEntry, error) {
	for {
		p.skipSpace()
		c, ok := p.peek()
		if !ok {
			return p.out, nil
		}
		switch {
		case c == '\n':
			p.next()
		case c == '#' || c == ';':
			p.skipComment()
		case c == '[':
			p.i++
			if err := p.header(); err != nil {
				return nil, err
			}
			// git は ] のあとに、同じ行で値を書くことを許す（[core] bare = true）
		case isAlpha(c):
			if p.section == "" {
				return nil, p.errorf("セクションの前に値があります")
			}
			if err := p.variable(); err != nil {
				return nil, err
			}
		default:
			return nil, p.errorf("読めない文字があります")
		}
	}
}

// header は "[" のあとを読む。[section]、[section "sub"]、古い形の [section.sub]。
func (p *cfgParser) header() error {
	var name []byte
	for {
		c, ok := p.next()
		if !ok || c == '\n' {
			return p.errorf("セクションの ] がありません")
		}
		switch {
		case c == ']':
			if len(name) == 0 {
				return p.errorf("セクションの名前が空です")
			}
			// 古い形の [section.sub] は、全体を小文字にする（git と同じ）
			p.section = string(name)
			return nil
		case isSpace(c):
			return p.subsection(string(name))
		case isKeyChar(c) || c == '.':
			name = append(name, lower(c))
		default:
			return p.errorf("セクションの名前に使えない文字があります")
		}
	}
}

// subsection は [section "sub"] の、名前のあとの空白からを読む。
func (p *cfgParser) subsection(name string) error {
	if len(name) == 0 || strings.Contains(name, ".") {
		return p.errorf("セクションの名前が正しくありません")
	}
	p.skipSpace()
	if c, ok := p.next(); !ok || c != '"' {
		return p.errorf("サブセクションの \" がありません")
	}
	var sub []byte
	for {
		c, ok := p.next()
		if !ok || c == '\n' {
			return p.errorf("サブセクションの \" が閉じていません")
		}
		switch c {
		case '"':
			if c, ok := p.next(); !ok || c != ']' {
				return p.errorf("セクションの ] がありません")
			}
			p.section = name + "." + string(sub)
			return nil
		case '\\':
			// git はサブセクションの \ を、次の 1 文字をそのまま使う印として扱う
			c, ok := p.next()
			if !ok || c == '\n' {
				return p.errorf("サブセクションの \" が閉じていません")
			}
			sub = append(sub, c)
		default:
			sub = append(sub, c)
		}
	}
}

// variable は、キーと値を 1 つ読む。
func (p *cfgParser) variable() error {
	var key []byte
	for {
		c, ok := p.peek()
		if !ok || !isKeyChar(c) {
			break
		}
		key = append(key, lower(c))
		p.i++
	}
	name := p.section + "." + string(key)
	p.skipSpace()
	c, ok := p.peek()
	if !ok || c == '\n' || c == '#' || c == ';' {
		// "=" のない行は真偽値の真
		p.out = append(p.out, cfgEntry{Name: name})
		return nil
	}
	if c != '=' {
		return p.errorf("キーのあとに = がありません")
	}
	p.i++
	v, err := p.value()
	if err != nil {
		return err
	}
	p.out = append(p.out, cfgEntry{Name: name, Value: v, HasValue: true})
	return nil
}

// value は "=" のあとを、行末（続きの行を含む）まで読む。
// 引用符の外の # / ; から行末はコメント。引用符の外の先頭と末尾の空白は取り除き、間の空白はそのまま残す。
func (p *cfgParser) value() (string, error) {
	var b []byte
	quoted := false
	// pending は、引用符の外で読んだ空白。あとに文字が続けばそのまま値に入れ、行末なら捨てる
	var pending []byte
	started := false
	for {
		c, ok := p.next()
		if !ok || c == '\n' {
			if quoted {
				return "", p.errorf("値の \" が閉じていません")
			}
			return string(b), nil
		}
		if !quoted && (c == '#' || c == ';') {
			p.skipComment()
			continue
		}
		if !quoted && isSpace(c) {
			if started {
				pending = append(pending, c)
			}
			continue
		}
		b = append(b, pending...)
		pending = pending[:0]
		started = true
		switch c {
		case '"':
			quoted = !quoted
		case '\\':
			e, ok := p.next()
			if !ok {
				return "", p.errorf("値の最後に \\ があります")
			}
			switch e {
			case '\n':
				// 行の続き。git は続きの行の先頭の空白を残す
			case 'n':
				b = append(b, '\n')
			case 't':
				b = append(b, '\t')
			case 'b':
				// git はバックスペースの文字そのものを入れる（前の文字を消すのではない）
				b = append(b, '\b')
			case '\\', '"':
				b = append(b, e)
			default:
				return "", p.errorf("値に読めないエスケープ（\\%c）があります", e)
			}
		default:
			b = append(b, c)
		}
	}
}
