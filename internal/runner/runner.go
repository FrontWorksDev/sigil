// Package runner は、ホストで外部コマンド（docker、git、delta）を実行する仕組みを 1 つにまとめる。
//
// 入力と追加の環境変数は、呼ぶ側が Opts で明示したときだけ渡す。以前は docker 用の実行が
// いつも os.Stdin をつないでいて、信頼できないリポジトリの中で動く git にも端末の入力が
// 渡っていた（issue #24、設計書 24 章）。
package runner

import (
	"io"
	"os"
	"os/exec"
)

// Opts は外部コマンドに渡す入出力と、追加の環境変数。
type Opts struct {
	// Env は sigil の環境（os.Environ()）の後ろに足す。同じ名前なら後のもの（Env）が勝つ。
	// シークレットの値は argv ではなくここで渡す（docker run -e NAME が値を読む）。
	Env []string
	// Stdin が nil なら何もつながない（子は /dev/null を読む）。
	// 端末の入力は、要る呼び出し（docker build）だけが明示して渡す。
	Stdin io.Reader
	// Stdout / Stderr が nil なら捨てる。
	Stdout io.Writer
	Stderr io.Writer
}

// Runner は外部コマンドを実行する。終了コードが 0 以外ならエラーを返す。
// テストでは偽物に差し替え、docker や git がなくても動くようにする。
type Runner interface {
	Run(name string, args []string, o Opts) error
}

// Exec は os/exec で実際にコマンドを実行する Runner。
type Exec struct{}

// Run は name を args で実行する。
func (Exec) Run(name string, args []string, o Opts) error {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), o.Env...)
	cmd.Stdin = o.Stdin
	cmd.Stdout = o.Stdout
	cmd.Stderr = o.Stderr
	return cmd.Run()
}
