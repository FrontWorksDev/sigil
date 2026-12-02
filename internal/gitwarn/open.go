package gitwarn

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// maxConfigSize は、設定ファイルとして読む大きさの上限。
const maxConfigSize = 1 << 20

// errNotRegular は、普通のファイルでないものを開こうとしたときのエラー。
var errNotRegular = errors.New("普通のファイルではありません")

// openRegular は、path を普通のファイルとして読み取り用に開く。なければ fs.ErrNotExist を包んだエラー。
//
// FIFO やデバイスを開くと止まったり、終わらない読み込みになったりするので、普通のファイル以外は開かない:
//   - follow が偽なら、Lstat で確かめ、O_NOFOLLOW で開く（シンボリックリンクは開かない）。
//     .git の中のものに使う（コンテナからは書けないが、リンクを置く理由もない）。
//   - follow が真なら、リンクをたどる。利用者の全体の設定は dotfiles の管理でリンクにすることが多いため。
//   - どちらも O_NONBLOCK で開き（確かめたあとで FIFO に差し替えられても止まらないように）、
//     開いたものを Fstat で確かめ直す。
func openRegular(path string, follow bool) (*os.File, error) {
	stat := os.Lstat
	flags := os.O_RDONLY | syscall.O_NONBLOCK
	if follow {
		stat = os.Stat
	} else {
		flags |= syscall.O_NOFOLLOW
	}
	fi, err := stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errNotRegular
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			// O_NOFOLLOW でリンクを開こうとした（確かめたあとで差し替えられた）
			return nil, errNotRegular
		}
		return nil, err
	}
	fi, err = f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, errNotRegular
	}
	return f, nil
}

// readRegular は、openRegular で開いたファイルを、max バイトまで読む。超えたらエラー。
// なければ (nil, false, nil)。
func readRegular(path string, follow bool, max int64) ([]byte, bool, error) {
	f, err := openRegular(path, follow)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(b)) > max {
		return nil, true, fmt.Errorf("%d バイトを超えています", max)
	}
	return b, true, nil
}
