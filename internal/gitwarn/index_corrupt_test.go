package gitwarn

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

// ientry は、テスト用に組み立てる index のエントリー。
type ientry struct {
	mode  uint32
	path  string
	ext   bool   // 拡張フラグ（版 3 以上）
	strip uint64 // 版 4 で前のパスから削る長さ
	raw   []byte // 指定すれば、パスの部分をこのバイト列にする（壊れた形を作るため）
}

// buildIndex は、版 version の index を組み立てる（末尾のチェックサムは oidLen バイトの 0）。
func buildIndex(version uint32, es []ientry, ext []byte) []byte {
	const oidLen = 20
	var b bytes.Buffer
	b.WriteString("DIRC")
	binary.Write(&b, binary.BigEndian, version)
	binary.Write(&b, binary.BigEndian, uint32(len(es)))
	for _, e := range es {
		start := b.Len()
		fixed := make([]byte, 40+oidLen+2)
		binary.BigEndian.PutUint32(fixed[24:28], e.mode)
		flags := uint16(len(e.path)) & 0x0fff
		if e.ext {
			flags |= 0x4000
		}
		binary.BigEndian.PutUint16(fixed[40+oidLen:], flags)
		b.Write(fixed)
		if e.ext {
			b.Write([]byte{0, 0})
		}
		if e.raw != nil {
			b.Write(e.raw)
			continue
		}
		if version == 4 {
			b.Write(encodeOffsetVarint(e.strip))
			b.WriteString(e.path)
			b.WriteByte(0)
			continue
		}
		b.WriteString(e.path)
		// 8 バイトにそろえる（NUL は 1〜8 バイト）
		n := b.Len() - start
		total := (n + 8) &^ 7
		b.Write(make([]byte, total-n))
	}
	b.Write(ext)
	b.Write(make([]byte, oidLen))
	return b.Bytes()
}

// encodeOffsetVarint は、git の varint.c の encode_varint。
func encodeOffsetVarint(v uint64) []byte {
	var buf [16]byte
	pos := len(buf) - 1
	buf[pos] = byte(v & 0x7f)
	for v >>= 7; v != 0; v >>= 7 {
		v--
		pos--
		buf[pos] = 0x80 | byte(v&0x7f)
	}
	return buf[pos:]
}

func TestFindGitlinkSynthetic(t *testing.T) {
	// 組み立てが正しいことを、壊れていない形で確かめる
	for _, v := range []uint32{2, 3, 4} {
		b := buildIndex(v, []ientry{{mode: 0o100644, path: "abc"}, {mode: 0o160000, path: "d/sub", strip: 1}}, nil) // 版 4 の path は、削ったあとに足す部分
		if v != 4 {
			b = buildIndex(v, []ientry{{mode: 0o100644, path: "abc"}, {mode: 0o160000, path: "abd/sub"}}, nil)
		}
		got, err := findGitlink(bytes.NewReader(b), int64(len(b)), 20)
		if err != nil || got != "abd/sub" {
			t.Errorf("版 %d: %q, %v", v, got, err)
		}
	}
	// 拡張（TREE など）は読み飛ばす
	ext := append([]byte("TREE\x00\x00\x00\x04"), 1, 2, 3, 4)
	b := buildIndex(2, []ientry{{mode: 0o100644, path: "a"}}, ext)
	if got, err := findGitlink(bytes.NewReader(b), int64(len(b)), 20); err != nil || got != "" {
		t.Errorf("拡張あり: %q, %v", got, err)
	}
}

func TestFindGitlinkSyntheticCorrupt(t *testing.T) {
	long := strings.Repeat("a", maxIndexPath-10)
	cases := map[string]struct {
		b    []byte
		size int // 0 なら len(b)
	}{
		"版 2 に拡張フラグ":    {b: buildIndex(2, []ientry{{mode: 0o100644, path: "a", ext: true}}, nil)},
		"拡張フラグの途中で終わる":  {b: buildIndex(3, []ientry{{mode: 0o100644, path: "a", ext: true}}, nil)[:12+62+1]},
		"版 4 の数がない":     {b: buildIndex(4, []ientry{{mode: 0o100644, raw: []byte{}}}, nil)[:12+62]},
		"版 4 の数が長すぎる":   {b: buildIndex(4, []ientry{{mode: 0o100644, raw: bytes.Repeat([]byte{0xff}, 12)}}, nil)},
		"版 4 の数の途中で終わる": {b: buildIndex(4, []ientry{{mode: 0o100644, raw: []byte{0x80}}}, nil)[:12+62+1]},
		"版 4 で削りすぎる":    {b: buildIndex(4, []ientry{{mode: 0o100644, path: "a", strip: 5}}, nil)},
		"版 4 のパスが終わらない": {b: buildIndex(4, []ientry{{mode: 0o100644, raw: []byte{0, 'a', 'b'}}}, nil)[:12+62+3]},
		"版 2 のパスが終わらない": {b: buildIndex(2, []ientry{{mode: 0o100644, raw: []byte("abc")}}, nil)[:12+62+3]},
		"そろえの途中で終わる":    {b: buildIndex(2, []ientry{{mode: 0o100644, raw: []byte("abc\x00")}}, nil)[:12+62+4]},
		"そろえが 0 でない":    {b: buildIndex(2, []ientry{{mode: 0o100644, raw: []byte("abc\x00\x01\x00\x00\x00\x00")}}, nil)},
		"版 4 の合わせたパスが長すぎる": {b: buildIndex(4, []ientry{
			{mode: 0o100644, path: long},
			{mode: 0o100644, path: strings.Repeat("b", 100)},
		}, nil)},
		"拡張の大きさが合わない": {b: buildIndex(2, []ientry{{mode: 0o100644, path: "a"}}, []byte("TREE\x00\x00\x10\x00"))},
	}
	for name, c := range cases {
		size := len(c.b)
		if c.size != 0 {
			size = c.size
		}
		var ce corruptError
		if _, err := findGitlink(bytes.NewReader(c.b), int64(size), 20); !errors.As(err, &ce) {
			t.Errorf("%s: 壊れたものとして扱われない: %v", name, err)
		}
	}
}

// size が実際より大きい（読む途中で変わった）ときも、拡張の途中で止まる。
func TestFindGitlinkExtensionTruncated(t *testing.T) {
	b := buildIndex(2, []ientry{{mode: 0o100644, path: "a"}}, []byte("TREE\x00\x00\x00\x20"))
	for _, size := range []int{len(b) + 100, len(b) + 4} {
		var ce corruptError
		if _, err := findGitlink(bytes.NewReader(b), int64(size), 20); !errors.As(err, &ce) {
			t.Errorf("size %d: %v", size, err)
		}
	}
	if !strings.Contains(corruptError("x").Error(), "index の形が正しくありません") {
		t.Error("Error() の文が違う")
	}
}
