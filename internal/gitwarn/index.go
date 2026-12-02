package gitwarn

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// 設計書 25 章「index の読み方」。index は .git の中にあり、コンテナからは書けない（ホストの git が書く）が、
// パスはコンテナが作業ツリーに作った名前から来る。形が崩れていたら、分からないものとして扱う。

// errSplitIndex は、split index（エントリーの一部が共有の index にある）で、確かめきれないときのエラー。
var errSplitIndex = errors.New("split index なので、共有の index にあるエントリーを確かめられません")

// maxIndexPath は、1 つのパスの長さの上限。NUL がないまま読み続けてメモリを使い切らないように。
const maxIndexPath = 1 << 16

const (
	modeTypeMask = 0o170000
	modeGitlink  = 0o160000
)

// findGitlink は、index の中から最初のサブモジュール（gitlink）のパスを返す。なければ空。
// size はファイルの大きさ、oidLen はオブジェクト ID のバイト数（SHA-1 は 20、SHA-256 は 32）。
// 見つけた時点で読むのをやめる。形が崩れていればエラー。
func findGitlink(r io.Reader, size int64, oidLen int) (string, error) {
	br := bufio.NewReader(r)
	var off int64
	read := func(n int) ([]byte, error) {
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil {
			return nil, errCorrupt("ファイルが途中で終わっています")
		}
		off += int64(n)
		return b, nil
	}

	hdr, err := read(12)
	if err != nil {
		return "", err
	}
	if string(hdr[:4]) != "DIRC" {
		return "", errCorrupt("index の印（DIRC）がありません")
	}
	version := binary.BigEndian.Uint32(hdr[4:8])
	if version < 2 || version > 4 {
		return "", errCorrupt(fmt.Sprintf("知らない版（%d）です", version))
	}
	count := binary.BigEndian.Uint32(hdr[8:12])

	// fixed は、パスの前の固定の長さ（stat の情報 40 バイト、オブジェクト ID、フラグ 2 バイト）
	fixed := 40 + oidLen + 2
	var prev []byte
	for i := uint32(0); i < count; i++ {
		// 数を偽っても、ファイルの終わりで read が失敗して止まる
		e, err := read(fixed)
		if err != nil {
			return "", err
		}
		mode := binary.BigEndian.Uint32(e[24:28])
		flags := binary.BigEndian.Uint16(e[fixed-2:])
		hlen := fixed
		if flags&0x4000 != 0 {
			if version < 3 {
				return "", errCorrupt("版 2 に拡張フラグがあります")
			}
			if _, err := read(2); err != nil {
				return "", err
			}
			hlen += 2
		}

		var path []byte
		if version == 4 {
			// 前のパスの末尾から削る長さと、NUL で終わる残りのパス。そろえはない
			strip, n, err := readOffsetVarint(br)
			if err != nil {
				return "", err
			}
			off += int64(n)
			if strip > uint64(len(prev)) {
				return "", errCorrupt("パスの前方圧縮が正しくありません")
			}
			suffix, err := readCString(br)
			if err != nil {
				return "", err
			}
			off += int64(len(suffix)) + 1
			path = append(append([]byte{}, prev[:uint64(len(prev))-strip]...), suffix...)
		} else {
			p, err := readCString(br)
			if err != nil {
				return "", err
			}
			off += int64(len(p)) + 1
			path = p
			// エントリー全体を 8 バイトにそろえる（NUL は 1〜8 バイト。うち 1 バイトは読んだ）
			total := (hlen + len(p) + 8) &^ 7
			if pad := total - hlen - len(p) - 1; pad > 0 {
				b, err := read(pad)
				if err != nil {
					return "", err
				}
				if !bytes.Equal(b, make([]byte, pad)) {
					return "", errCorrupt("エントリーのそろえが正しくありません")
				}
			}
		}
		if len(path) > maxIndexPath {
			return "", errCorrupt("パスが長すぎます")
		}
		if mode&modeTypeMask == modeGitlink {
			return string(path), nil
		}
		prev = path
	}

	// エントリーのあとの拡張。split index（link）なら、共有の index にエントリーがあるので確かめきれない。
	// 末尾のチェックサム（oidLen バイト）の手前まで読む
	for off+8 <= size-int64(oidLen) {
		h, err := read(8)
		if err != nil {
			return "", err
		}
		if string(h[:4]) == "link" {
			return "", errSplitIndex
		}
		n := int64(binary.BigEndian.Uint32(h[4:8]))
		if n > size-int64(oidLen)-off {
			return "", errCorrupt("拡張の大きさが正しくありません")
		}
		if _, err := io.CopyN(io.Discard, br, n); err != nil {
			return "", errCorrupt("ファイルが途中で終わっています")
		}
		off += n
	}
	return "", nil
}

type corruptError string

func (e corruptError) Error() string {
	return "index の形が正しくありません（" + string(e) + "）"
}

func errCorrupt(msg string) error { return corruptError(msg) }

// readCString は、NUL までを読み、NUL を除いて返す。長すぎればエラー。
func readCString(br *bufio.Reader) ([]byte, error) {
	var b []byte
	for {
		c, err := br.ReadByte()
		if err != nil {
			return nil, errCorrupt("ファイルが途中で終わっています")
		}
		if c == 0 {
			return b, nil
		}
		if len(b) >= maxIndexPath {
			return nil, errCorrupt("パスが長すぎます")
		}
		b = append(b, c)
	}
}

// readOffsetVarint は、git の index の版 4 が使う可変長の数（varint.c の decode_varint）を読む。
// 読んだバイト数も返す。
func readOffsetVarint(br *bufio.Reader) (uint64, int, error) {
	c, err := br.ReadByte()
	if err != nil {
		return 0, 0, errCorrupt("ファイルが途中で終わっています")
	}
	n := 1
	val := uint64(c & 0x7f)
	for c&0x80 != 0 {
		if n >= 10 {
			return 0, n, errCorrupt("可変長の数が長すぎます")
		}
		c, err = br.ReadByte()
		if err != nil {
			return 0, n, errCorrupt("ファイルが途中で終わっています")
		}
		n++
		val = ((val + 1) << 7) | uint64(c&0x7f)
	}
	return val, n, nil
}
