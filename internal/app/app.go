// Package app は sigil のサブコマンドの振り分けと、全体の流れを受け持つ。
package app

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/project"
	"github.com/FrontWorksDev/sigil/internal/secret"
	"github.com/FrontWorksDev/sigil/internal/ui"
)

// usage は普通の説明を主にし、メッセージに出てくる用語は〔〕で添える程度にする（issue #3）。
const usage = `使い方:
  sigil                   プロジェクトのコンテナに入る（なければ作る）〔領域に入る／領域展開〕
  sigil <command...>      コンテナ内でコマンドを実行   例: sigil nvim .   sigil claude
  sigil -- <command...>   stop / build などと同名のコマンドをコンテナ内で実行
  sigil stop              このプロジェクトのコンテナを削除（ボリュームは残す。.sigil を変えたら一度これ）〔領域解除〕
  sigil purge             このプロジェクトのコンテナとボリュームを、確かめてから削除〔領域の浄化〕
  sigil ls                sigil のコンテナの一覧〔展開中の領域〕
  sigil check             隔離が効いているか、コンテナ内で確認〔結界の点検〕
  sigil build [args...]   イメージを作る（追加の引数は docker build へ）〔紋章の鋳造〕
  sigil commit [-- <path>...]
                          コンテナで用意した銘で、確認してコミット・push〔刻印の儀〕
  sigil help              この説明
  sigil --version         sigil の版（-V でも）

設定:
  <project>/.sigil                渡す環境変数名とポート、読み取り専用のフォルダ（変わるたびに確認）〔契約〕
  <project>/.env                  値（1Password の op:// 参照、キーチェーンの keychain:// 参照）
  ~/.config/sigil/config          全プロジェクト共通の環境変数名とポート、読む専用キーチェーン、ro_root
  ~/.config/sigil/secrets.env     全プロジェクト共通の値

環境変数:
  SIGIL_IMAGE     イメージ名（既定 sigil:latest）
  SIGIL_CONTEXT   sigil build で、埋め込みの代わりに使うビルドコンテキスト
  SIGIL_PLAIN     1 にすると演出（魔法陣やスピナー）を止める。NO_COLOR なら色だけ止める
  SIGIL_GLYPHS    greek にすると、魔法陣の外周をルーン文字ではなくギリシャ文字にする

`

// Run は sigil を実行し、終了コードを返す。
func Run(args []string, d Deps) int {
	if err := run(args, d); err != nil {
		printError(d.Stderr, err)
		return 1
	}
	return 0
}

func info(d Deps, format string, a ...any) {
	fmt.Fprintf(d.Stderr, "sigil: "+format+"\n", a...)
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// run は、サブコマンドごとに、要るものだけを用意してから動く。順序には理由がある（設計書 5 章・12 章）:
//  1. help / --version は、docker の有無も op の一時ファイルも見ずに答える
//  2. 環境の下準備（op の一時ファイルを消す、改名前の環境変数の注意）と、docker の確認。commit は docker がなくても止めない
//  3. build / ls は、プロジェクトを特定しない
//  4. それ以外は、プロジェクトを特定してから動く。結界を張れない場所なら、docker を呼ぶ前に止める
func run(args []string, d Deps) error {
	name := first(args)
	switch name {
	case "help", "-h", "--help":
		// 標準出力が端末のときだけバナーを付ける（パイプでは説明だけにする）
		newStdoutUI(d).Banner()
		fmt.Fprint(d.Stdout, usage)
		return nil
	case "--version", "-V":
		// help と同じく、op run や docker の確認より前に答える（不具合の報告のときに、
		// docker や 1Password がなくても版を確かめられるように）。
		// サブコマンドの version は用意しない。コンテナ内の version を -- なしで実行できるように（issue #6）。
		// 後ろの引数は黙って捨てずにエラーにする。以前は -V がコンテナに渡っていたので、
		// sigil -V cmd のつもりで打った人が、cmd が動かなかったことに気づけるように。
		if len(args) > 1 {
			return fmt.Errorf("%s には引数を付けられません（コンテナ内で実行するなら sigil -- %s ...）", args[0], args[0])
		}
		printVersion(d)
		return nil
	}

	prepareEnv(d)

	// commit は、コンテナでフックを実行するときだけ docker を使う。フックのないリポジトリでは
	// docker がなくてもコミットできるよう、ここでは止めない（要るときに commitCmd が同じエラーにする）。
	dockerPath, err := d.LookPath("docker")
	if err != nil && name != "commit" {
		return errNoDocker()
	}
	client := docker.Client{R: d.Runner, Stderr: d.Stderr}
	u := newUI(d)

	switch name {
	case "build":
		return build(d, u, args[1:])
	case "ls":
		return ls(d)
	}

	// ここから先はプロジェクトを特定してから動く。危険な場所なら、docker を呼ぶ前に止める。
	w, err := resolveWorkspace(d)
	if err != nil {
		return err
	}
	switch name {
	case "stop":
		return stop(d, client, w.p)
	case "purge":
		return purge(d, client, w.p)
	case "commit":
		// -- の後ろのパスは今いるフォルダから読むので、Root と同じくリンクを解いた cwd を渡す
		return commitCmd(d, u, w.p, w.cwd, args[1:])
	}
	return enter(d, u, client, dockerPath, w, args)
}

// prepareEnv は、op run から起動し直された側なら、op run に渡した一時ファイルを消す。
// 一時ファイルはもう読まれている。中身は参照（op://...）だけで秘密の値ではないが、残しておく理由もない。
// 起動し直された側でなければ、改名前の環境変数の注意を出す（起動し直した側で二重に出さないため）。
func prepareEnv(d Deps) {
	if _, inner := d.LookupEnv(secret.InnerEnv); inner {
		if dir, ok := d.LookupEnv(opTempEnv); ok && dir != "" {
			removeOpTemp(dir)
		}
		return
	}
	warnLegacyEnv(d)
}

// workspace は、特定したプロジェクトと、その周りの場所。
type workspace struct {
	p    project.Project
	home string
	dirs dirs
	// cwd は、シンボリックリンクを解いたカレントディレクトリ（Root も解決済みなので、比べられるように）。
	// 解けなければ、そのままの cwd。
	cwd string
}

// resolveWorkspace は、カレントディレクトリからプロジェクトを特定する。結界を張れない場所ならエラー。
func resolveWorkspace(d Deps) (workspace, error) {
	cwd, err := d.Getwd()
	if err != nil {
		return workspace{}, err
	}
	home, err := d.UserHomeDir()
	if err != nil {
		return workspace{}, err
	}
	dd := newDirs(d, home)
	// sigil の設定と承認記録もマウントさせない（コンテナから書き換えられると、承認を偽造できる）。
	// プロジェクトは .git の場所で決め、git は呼ばない（設計書 24 章）
	p, err := project.Resolve(cwd, home, []string{dd.config, dd.state})
	if err != nil {
		return workspace{}, lore("ここに結界は張れません", err)
	}
	if p.IgnoredGit != "" {
		// 見つけた .git を使わなかったときは、今いるフォルダをプロジェクトにした理由を知らせる。
		// 黙っていると、サブフォルダごとにコンテナができたり、sigil commit が分かりにくいエラーになったりする。
		// パスはコンテナのコードが決められるので、見える形に直す。改行で偽の sigil: の行を作られないよう、
		// 改行とタブも見える形にする（EscapeLine）
		info(d, "注意: %s は使いません（%s）。%s をプロジェクトにします",
			ui.EscapeLine(p.IgnoredGit), p.IgnoredGitReason, ui.EscapeLine(p.Root))
	}
	realCwd, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		realCwd = cwd
	}
	return workspace{p: p, home: home, dirs: dd, cwd: realCwd}, nil
}

// enter は、コンテナを用意し（なければ作り）、docker exec に置き換えてコマンドを実行する。
// sigil check、sigil -- <command...>、sigil <command...>、引数なし（ログインシェル）を受け持つ。
func enter(d Deps, u *ui.UI, client docker.Client, dockerPath string, w workspace, args []string) error {
	cmd := args
	switch first(args) {
	case "check":
		// 名前ではなく絶対パスで実行する。コンテナの PATH では、プロジェクトのコードが書き込める ~/go/bin や
		// ~/.cargo/bin が /usr/local/bin より前にあり、そこに置かれた偽の sigil-check が、このプロジェクトの
		// 環境変数（トークンなど）付きで動いてしまうため（設計書 11 章・21 章、issue #23）。
		cmd = []string{"/usr/local/bin/sigil-check"}
	case "--":
		cmd = args[1:]
	}
	if len(cmd) == 0 {
		cmd = []string{"bash", "-l"}
	}

	replaced, err := ensureContainer(d, u, client, w.p, w.home, w.dirs, args)
	if err != nil {
		return err
	}
	if replaced {
		// op run に置き換えた（本物の Exec なら、ここには来ない）。
		// 偽物の Exec のときに、そのままコンテナ作成や exec に進まないよう、ここで終える。
		return nil
	}

	// sigil check の色は、コンテナ内の sigil-check が決める（標準出力が端末なら色を付ける）。
	// ホストで NO_COLOR / SIGIL_PLAIN などにより色を止めているときは、それを伝える。
	// 値は秘密ではないので、コマンドラインに載せてよい。
	var env []string
	if first(args) == "check" && ui.DetectMode(d.StdoutIsTerminal(), d.LookupEnv) != ui.Color {
		env = []string{"NO_COLOR=1"}
	}
	// 作業フォルダは、シンボリックリンクを解決した cwd から決める（Root も解決済みなので）
	argv := append([]string{"docker"},
		docker.ExecArgs(w.p.ContainerName, w.p.Workdir(w.cwd), d.IsTerminal(), env, cmd)...)
	// docker に置き換え、Neovim や Claude Code に端末をそのまま渡す。
	// 置き換える前に、演出で変えた端末の状態（カーソルの非表示、色、描いていた行）を必ず戻す。
	// 戻さないと、Neovim や Claude Code の画面が壊れる。
	u.Restore()
	if err := d.Exec(dockerPath, argv, d.Environ()); err != nil {
		return loref("領域に入れませんでした", "docker exec を起動できませんでした: %w", err)
	}
	// 本物の Exec は戻らない。偽物のときに、ここで止める。
	return nil
}

// errNoDocker は、docker が見つからないときのエラー。
func errNoDocker() error {
	return lore("領域を開く術がありません", errors.New("docker が見つかりません。Docker Desktop をインストールしてください"))
}

// newStdoutUI は、標準出力に飾って書くための UI を返す（sigil ls / help）。
// 標準出力がパイプやリダイレクトなら Plain になり、今までどおりの出力を保つ。
func newStdoutUI(d Deps) *ui.UI {
	mode := ui.DetectMode(d.StdoutIsTerminal(), d.LookupEnv)
	var cols, rows int
	if mode != ui.Plain {
		// 標準エラーだけリダイレクトされていても測れるよう、標準出力の端末で測る
		cols, rows = d.StdoutTermSize()
	}
	return ui.New(d.Stdout, ui.Options{Mode: mode, Cols: cols, Rows: rows})
}

// newUI は、標準エラーが端末か、NO_COLOR などの環境変数から、演出のしかたを決める。
func newUI(d Deps) *ui.UI {
	mode := ui.DetectMode(d.StderrIsTerminal(), d.LookupEnv)
	var cols, rows int
	if mode != ui.Plain {
		cols, rows = d.TermSize()
	}
	return ui.New(d.Stderr, ui.Options{
		Mode:  mode,
		Cols:  cols,
		Rows:  rows,
		Greek: lookup(d, ui.GlyphsEnv, "") == "greek",
		After: d.After,
	})
}

// warnLegacyEnv は、改名前の環境変数が設定されていて、新しい名前が設定されていなければ注意を出す。
// 改名前の名前は読まないので、黙っていると、指定したはずのイメージなどが使われず気づきにくいため。
func warnLegacyEnv(d Deps) {
	for _, name := range []string{"IMAGE", "CONTEXT"} {
		oldName, newName := "DEVBOX_"+name, "SIGIL_"+name
		if _, ok := d.LookupEnv(oldName); !ok {
			continue
		}
		if _, ok := d.LookupEnv(newName); !ok {
			info(d, "注意: %s は読みません（sigil に改名しました）。%s を使ってください", oldName, newName)
		}
	}
}

func lookup(d Deps, key, def string) string {
	if v, ok := d.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func imageName(d Deps) string {
	return lookup(d, "SIGIL_IMAGE", "sigil:latest")
}
