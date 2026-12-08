package gitcommit

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/runner"
	"github.com/FrontWorksDev/sigil/internal/ui"
)

// SafeConfig は、信頼できないリポジトリの設定で git がコマンドを実行しないようにする -c オプション。
// フックや fsmonitor は、ホストで任意のコードを動かす経路になるため無効にする。
var SafeConfig = []string{
	"-c", "core.hooksPath=/dev/null",
	"-c", "core.fsmonitor=false",
	"-c", "submodule.recurse=false",
	"-c", "diff.ignoreSubmodules=all",
}

// SafePath は、ホストの git に渡す PATH を作る。空の項目・相対パス・プロジェクト（root）の中を
// 指す項目を取り除く。git は -C root で動くので、相対パスや空の項目（PATH の先頭の : など）は
// root から探される。そこはコンテナが書ける作業ツリーで、署名のプログラム（ssh-keygen・gpg）、
// push の ssh、filter のコマンドなど、git が名前で起動するものを置き換えられてしまう。
// 絶対パスでも root の中を指すもの（リンクを解いた先も含む）は、同じ理由で外す。
// 利用者がそこに置いた道具は git の中からは使えなくなるが、sigil commit の git が使うのは
// 署名・ssh・filter など、ふつうはプロジェクトの外に入っているものなので、受け入れる。
func SafePath(path, root string) string {
	roots := []string{filepath.Clean(root)}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		roots = append(roots, r)
	}
	var keep []string
	for _, e := range filepath.SplitList(path) {
		if e == "" || !filepath.IsAbs(e) {
			continue
		}
		cands := []string{filepath.Clean(e)}
		if r, err := filepath.EvalSymlinks(e); err == nil {
			cands = append(cands, r)
		}
		if !insideAny(cands, roots) {
			keep = append(keep, e)
		}
	}
	return strings.Join(keep, string(filepath.ListSeparator))
}

// insideAny は、cands のどれかが roots のどれかと同じか、その下にあるかを返す。
// 大文字と小文字を区別しないファイルシステム（macOS の既定）もあるので、区別せずに比べる
// （取り除きすぎても、git が見つけられないだけで安全側）。
func insideAny(cands, roots []string) bool {
	for _, c := range cands {
		for _, r := range roots {
			rel, err := filepath.Rel(strings.ToLower(r), strings.ToLower(c))
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return true
			}
		}
	}
	return false
}

// Git は、ホストの git を安全な設定で呼ぶ。
type Git struct {
	R    runner.Runner
	Root string
	Env  []string
}

// Out は git -C Root SafeConfig... args... を実行し、標準出力を返す。
// 失敗時のエラーには標準エラーを含めるが、端末を操作されないよう Escape する。
func (g Git) Out(stdin io.Reader, args ...string) (string, error) {
	var errb bytes.Buffer
	return g.run(stdin, &errb, &errb, args)
}

// Interactive は Out と同じ安全な設定で実行するが、標準エラーを stderr にも流す。
// 署名の進み具合など、git が出す表示を利用者に見せるため。
// 流すときは ui.Escape を通す。git の出力にはコンテナが作った文字列（ファイル名など）が
// 混じりうるので、制御文字で画面を操作されないようにする。
// パスフレーズや pinentry の問い合わせは /dev/tty に出るので、これで損なわれない。
// 失敗時のエラー文には、Out と同じく標準エラーの内容（Escape 済み）を含める。
// 標準出力は取り込んで返す。
func (g Git) Interactive(stdin io.Reader, stderr io.Writer, args ...string) (string, error) {
	var errb bytes.Buffer
	return g.run(stdin, io.MultiWriter(ui.NewEscapeWriter(stderr), &errb), &errb, args)
}

// run は git を実行する。errb が nil でなければ、失敗時のエラー文に標準エラーの内容を使う。
func (g Git) run(stdin io.Reader, stderr io.Writer, errb *bytes.Buffer, args []string) (string, error) {
	full := append([]string{"-C", g.Root}, SafeConfig...)
	full = append(full, args...)
	var out bytes.Buffer
	err := g.R.Run("git", full, runner.Opts{Env: g.Env, Stdin: stdin, Stdout: &out, Stderr: stderr})
	if err != nil {
		if errb == nil {
			errb = &bytes.Buffer{}
		}
		sub := ""
		if len(args) > 0 {
			sub = args[0]
		}
		msg := strings.TrimSpace(ui.Escape(errb.String()))
		if msg == "" {
			msg = ui.Escape(err.Error())
		}
		return "", fmt.Errorf("git %s に失敗しました: %s", ui.EscapeLine(sub), msg)
	}
	return out.String(), nil
}

// With は Env を足したコピーを返す。元の Git は変えない。
func (g Git) With(env ...string) Git {
	g.Env = append(append([]string(nil), g.Env...), env...)
	return g
}
