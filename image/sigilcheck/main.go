// sigil-check は、コンテナの中から隔離が効いているかを確かめる（使い方: ホストで sigil check）。
//
// イメージのビルドでコンパイルされ、/usr/local/bin/sigil-check に置かれる（設計書 11 章、issue #23）。
// コンテナの中で、信頼できないプロジェクトのコードと同じ環境で動き、出力はホストの端末に流れる。
// sigil 本体のパッケージは import しない（ビルドコンテキストには、このフォルダだけを書き出す）。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func main() {
	// statusline は Claude Code のステータスライン（設計書 27 章）。点検とは別の動きで、何も確かめない
	if len(os.Args) > 1 && os.Args[1] == "statusline" {
		os.Exit(statuslineSafe(os.Stdin, os.Stdout))
	}
	os.Exit(runSafe(os.Stdout, realSys(), colorEnabled()))
}

// runSafe は run を実行し、想定外の panic を失敗として扱う。
// panic の値やスタックトレース（値を含みうる）は出さない。
func runSafe(w io.Writer, s *sys, color bool) (code int) {
	defer func() {
		if recover() != nil {
			fmt.Fprintln(w, "  ✗ 点検の途中で想定外のエラーが起きた")
			code = 1
		}
	}()
	return run(w, s, color)
}

func run(w io.Writer, s *sys, color bool) int {
	if render(w, check(s), color) {
		return 1
	}
	return 0
}

// 色は、標準出力が端末で、NO_COLOR がないときだけ付ける（パイプやリダイレクトでは素のテキスト）。
// ホストで色を止めているときは、sigil check が NO_COLOR=1 を渡してくる。
func colorEnabled() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""
}

var errNotRegular = errors.New("普通のファイルではない")

// cmdTimeout は、外への問い合わせとツールの版の問い合わせを打ち切る時間（テストでは短くする）。
var cmdTimeout = 10 * time.Second

const outLimit = 64 << 10

func realSys() *sys {
	return &sys{
		lookupEnv: os.LookupEnv,
		environ:   os.Environ,
		lstat: func(p string) (fs.FileMode, error) {
			fi, err := os.Lstat(p)
			if err != nil {
				return 0, err
			}
			return fi.Mode(), nil
		},
		isDir: func(p string) bool {
			fi, err := os.Stat(p)
			return err == nil && fi.IsDir()
		},
		tryWrite: func(dir string) error {
			// 毎回違う名前で、新しく作る（O_EXCL）。決まった名前だと、同じ名前のものが先にあるだけで
			// 失敗し、書き込めるのに「読み取り専用」に見える。シンボリックリンクもたどらない
			f, err := os.CreateTemp(dir, ".sigil-write-test-")
			if err != nil {
				return err
			}
			f.Close()
			os.Remove(f.Name())
			return nil
		},
		tryOpenWrite: func(p string) error {
			// O_CREATE も O_TRUNC も付けないので、作らず、中身も変えない。O_NONBLOCK は、FIFO に
			// 差し替えられていても止まらないため。O_NOFOLLOW でシンボリックリンクはたどらない
			f, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
			if err != nil {
				return err
			}
			return f.Close()
		},
		readFile: func(p string) ([]byte, error) {
			// O_NONBLOCK で開き、普通のファイルだけを読む。プロジェクトのコードが hosts.yml を FIFO にすると、
			// ふつうに開くだけで止まり、点検が終わらなくなるため
			f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			fi, err := f.Stat()
			if err != nil {
				return nil, err
			}
			if !fi.Mode().IsRegular() {
				return nil, errNotRegular
			}
			return io.ReadAll(io.LimitReader(f, 1<<20))
		},
		lookPath: exec.LookPath,
		resolve: func(p string) string {
			if r, err := filepath.EvalSymlinks(p); err == nil {
				return r
			}
			return p
		},
		user: func() (int, string) {
			uid := os.Getuid()
			name := strconv.Itoa(uid)
			if u, err := user.LookupId(name); err == nil {
				name = u.Username
			}
			return uid, name
		},
		rateLimit: func(tok string) (int, http.Header, error) {
			roots, err := loadRoots(caFile)
			if err != nil {
				return 0, nil, err
			}
			return newRateLimit(rateLimitURL, roots, cmdTimeout)(tok)
		},
		version: toolVersion,
		now:     time.Now,
	}
}

// noHome は、版を問い合わせるコマンドに渡す HOME。存在しない場所なので、設定は何も読まれず、何も書かれない。
const noHome = "/nonexistent"

// writableHomeTools は、HOME に書き込めないと版を出さないコマンド（wakatime-cli はログのフォルダを作る）。
// これには、呼び出しのたびに作る空のフォルダを渡し、終わったら消す。ほかのコマンドに空のフォルダを渡さないのは、
// go が版を出したあと裏でテレメトリーを ~/.config/go に書き、消したあとにフォルダが残るため（GOTELEMETRY では止まらない）。
var writableHomeTools = map[string]bool{"wakatime-cli": true}

// toolEnv は、版を問い合わせるコマンドに渡す環境変数。トークンなどの秘密は渡さない。
// PATH はイメージの場所だけにし、GOTOOLCHAIN=local で go に toolchain を取りに行かせない。
// HOME は本物ではなく、noHome（writableHomeTools は空のフォルダ）にする。HOME の下は同じプロジェクトの
// コードが書けるので、そこの設定から書き込める場所のコードを実行してしまい、点検の結果（版の行）を
// 偽れたため（yarn 1 は ~/.yarnrc の yarn-path の JS を実行する。composer はグローバルのプラグインを、
// luarocks は ~/.luarocks の Lua の設定を読む）。XDG_* や COMPOSER_HOME は渡さないので、既定の HOME の下になる。
func toolEnv(home string) []string {
	return []string{
		"PATH=/usr/local/bin:/usr/local/go/bin:/usr/local/cargo/bin:/usr/bin:/bin",
		"HOME=" + home,
		"LANG=C.UTF-8",
		"GOTOOLCHAIN=local",
		// 更新はイメージの作り直しで行う（イメージの ENV と同じ）。claude --version で自分を更新させない
		"DISABLE_AUTOUPDATER=1",
		"RUSTUP_HOME=/usr/local/rustup",
		"CARGO_HOME=/usr/local/cargo",
	}
}

// limitedBuffer は、上限を超えた分を捨てる。
type limitedBuffer struct{ b []byte }

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if room := outLimit - len(l.b); room > 0 {
		if len(p) > room {
			l.b = append(l.b, p[:room]...)
		} else {
			l.b = append(l.b, p...)
		}
	}
	return len(p), nil
}

func toolVersion(path, name string) string {
	// go は version サブコマンド、lua5.1 は -v（標準エラーに出す）で版を出す
	args := []string{"--version"}
	switch name {
	case "go":
		args = []string{"version"}
	case "lua5.1":
		args = []string{"-v"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	// path は確かめたあとの解決済みのパス。argv[0] は、シェルで実行したときと同じく名前にする
	// （bat → batcat のように、argv[0] で動きを変えるものがあるため）
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Args[0] = name
	// 作業フォルダはプロジェクトではなく / にする（go.mod の toolchain や .npmrc を読ませない）
	cmd.Dir = "/"
	home := noHome
	if writableHomeTools[name] {
		if h, err := os.MkdirTemp("", "sigil-check-home-"); err == nil {
			home = h
			defer os.RemoveAll(h)
		}
	}
	cmd.Env = toolEnv(home)
	cmd.WaitDelay = time.Second
	var out limitedBuffer
	cmd.Stdout = &out
	if name == "lua5.1" {
		cmd.Stderr = &out
	}
	_ = cmd.Run()
	return firstLine(string(out.b))
}
