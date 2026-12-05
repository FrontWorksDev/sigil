// Package docker は、docker コマンドの引数の組み立てと実行を受け持つ。
package docker

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/config"
	"github.com/FrontWorksDev/sigil/internal/project"
)

const (
	// LayoutLabel は、コンテナのマウント配置の版を示すラベル。
	// 配置を変えたら LayoutVersion を上げ、古いコンテナを作り直してもらう。
	LayoutLabel   = "sigil.layout"
	LayoutVersion = "6"
	// ProjectLabel は、コンテナがどのプロジェクトのものかを示すラベル。sigil ls で使う。
	ProjectLabel = "sigil.project"
	// ReadOnlyLabel は、承認した ro のマウント（解決したパスとマウント先の JSON）を残すラベル。
	// docker は docker start のたびにマウント元のパスを解決し直すので、停止中のコンテナを起動する前に、
	// パスが作成時から差し替えられていないかを、このラベルと比べて確かめる（20 章「既存のコンテナ」）。
	ReadOnlyLabel = "sigil.ro"
	// ClaudeLabel は、/etc/claude-code に読み取り専用でマウントした神託（Claude Code の共通の設定）の、
	// 解決したホスト側のパスを残すラベル。なければ空。停止中のコンテナを起動する前に、
	// 作成時から差し替えられていないかを確かめる（22 章）。
	ClaudeLabel = "sigil.claude"
	// GitLabel は、作成時に <ProjectRoot>/.git を読み取り専用でマウントしたか（"1" / "0"）を残すラベル（25 章）。
	// .git なしで作ったコンテナでは、あとからできた .git をコンテナが書けるので、入るときに知らせるために使う。
	GitLabel = "sigil.git"

	containerHome = "/home/dev"
)

// RunSpec は、コンテナを作るのに必要な情報。
type RunSpec struct {
	Name          string
	ProjectRoot   string // ホスト側のプロジェクトのパス
	ContainerPath string // コンテナ内のプロジェクトのパス
	Home          string // ホストのホームディレクトリ（nvim の設定の場所を決めるためだけに使う）
	Image         string
	HasGit        bool // <ProjectRoot>/.git がある
	HasNvimConfig bool // <Home>/.config/nvim がある
	Envs          []string
	Ports         []config.Port
	// SecretEnv は、docker のプロセスにだけ環境として渡す "NAME=値"（キーチェーンから読んだ値など）。
	// RunArgs は使わない。値をコマンドライン（ps で誰でも見える）に載せず、
	// Envs の "-e NAME" で docker がこの環境から値を読む。
	SecretEnv []string
	// ReadOnly は、.sigil の ro で読み取り専用にマウントするフォルダ（20 章）。
	// Host は project.ResolveMounts で確かめ、シンボリックリンクを解決したもの。
	ReadOnly []project.Mount
	// ClaudeShared は、神託のフォルダの、project.ResolveClaudeShared で確かめて解決したパス（22 章）。
	// 空ならマウントしない。
	ClaudeShared string
}

// EncodeReadOnly は、ReadOnlyLabel の値を作る。マウントがなければ "[]"。
func EncodeReadOnly(ms []project.Mount) string {
	if len(ms) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ms)
	if err != nil {
		// 文字列だけの構造体なので失敗しない
		panic(err)
	}
	return string(b)
}

// DecodeReadOnly は、ReadOnlyLabel の値を読む。空ならマウントはない。
func DecodeReadOnly(v string) ([]project.Mount, error) {
	if v == "" {
		return nil, nil
	}
	var ms []project.Mount
	if err := json.Unmarshal([]byte(v), &ms); err != nil {
		return nil, fmt.Errorf("%s ラベルを読めません: %w", ReadOnlyLabel, err)
	}
	return ms, nil
}

// gitLabelValue は GitLabel の値。
func gitLabelValue(hasGit bool) string {
	if hasGit {
		return "1"
	}
	return "0"
}

// RunArgs は docker run の引数を返す。
//
// ホーム、~/.ssh、~/.aws、Docker ソケットは絶対にマウントしない。
// コンテナに渡すのは、プロジェクトのフォルダと、ここで明示したものだけ。
func RunArgs(s RunSpec) []string {
	args := []string{
		"run", "-d", "--init",
		"--name", s.Name,
		"--hostname", "sigil",
		// プロジェクトごとのネットワークに入れる（設計書 26 章）。既定の bridge では、ほかのプロジェクトの
		// コンテナが 0.0.0.0 で待ち受けているものに接続できた（issue #40）。docker run の前に EnsureNetwork で
		// ラベルを確かめておくこと
		"--network", NetworkName(s.Name),
		"--label", ProjectLabel + "=" + s.ProjectRoot,
		"--label", LayoutLabel + "=" + LayoutVersion,
		// ro がなくても必ず付ける。docker run のラベルはイメージのラベルより優先されるので、
		// イメージ（ベースのイメージを含む）が sigil.ro を持っていても、その値を受け継がない
		"--label", ReadOnlyLabel + "=" + EncodeReadOnly(s.ReadOnly),
		// 神託がなくても空で必ず付ける（sigil.ro と同じく、イメージのラベルを受け継がないように）
		"--label", ClaudeLabel + "=" + s.ClaudeShared,
		// .git がなくても "0" で必ず付ける（イメージのラベルを受け継がないように）
		"--label", GitLabel + "=" + gitLabelValue(s.HasGit),
		// 権限を最小にし、setuid などで権限を取り戻させない
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"-v", s.ProjectRoot + ":" + s.ContainerPath,
	}
	if s.HasGit {
		// .git には、ホストの git が実行する hooks や config がある。
		// コンテナから書き換えられると、ホストで git を使ったときに任意のコードが動くので読み取り専用にする。
		args = append(args, "-v", s.ProjectRoot+"/.git:"+s.ContainerPath+"/.git:ro")
	}
	for _, m := range s.ReadOnly {
		// 別のリポジトリを参照のために読ませるだけなので、書き込めないようにする。
		// 解決したパスを渡し、途中のシンボリックリンクを docker にたどらせない
		args = append(args, "-v", m.Host+":"+m.Container+":ro")
	}
	if s.HasNvimConfig {
		// Neovim の設定はホストの Neovim も読むので、コンテナから書き換えさせない。
		args = append(args, "-v", s.Home+"/.config/nvim:"+containerHome+"/.config/nvim:ro")
	}
	if s.ClaudeShared != "" {
		// 神託（全プロジェクト共通の CLAUDE.md・MCP・プラグインの指定・skills）を、Claude Code の管理用ディレクトリに渡す。
		// コンテナから書き換えられると、ほかのプロジェクトの Claude Code の設定を変えられるので、読み取り専用にする。
		// --mount は値が CSV として解釈され、パスのカンマからマウントの指定を差し込めるので使わない（21 章）
		args = append(args, "-v", s.ClaudeShared+":/etc/claude-code:ro")
	}
	args = append(args,
		"-e", "SIGIL_PROJECT_DIR="+s.ContainerPath,
		// コンテナ内では所有者が違って見えるので、git に安全なフォルダとして教える
		"-e", "GIT_CONFIG_COUNT=1",
		"-e", "GIT_CONFIG_KEY_0=safe.directory",
		"-e", "GIT_CONFIG_VALUE_0="+s.ContainerPath,
	)
	for _, v := range ProjectVolumes(s.Name) {
		// プロジェクトごとのキャッシュ類（設計書 21 章）。docker run の前に EnsureVolumes でラベルを確かめておくこと
		args = append(args, "-v", v.Name+":"+v.Target)
	}
	args = append(args,
		// gh のキャッシュ（gh run view --log が保存する Actions のログなど）は、そのリポジトリの
		// 非公開のデータで、CI に出た秘密を含むこともある。共有の ~/.cache に置くと、ほかの
		// プロジェクトのコードから読めてしまうので、このコンテナだけのメモリ上に置いた（issue #12）。
		// ~/.cache をプロジェクトごとのボリュームにした（issue #7）あとも、秘密を含みうるログを
		// ディスクに残さないために残す。コンテナを止めると消えるが、ログはまた取りに行くだけなので困らない。
		"--tmpfs", containerHome+"/.cache/gh:rw,noexec,nosuid,nodev",
	)
	for _, e := range s.Envs {
		// 値は付けない。docker が sigil のプロセスの環境から読むので、
		// 値がコマンドライン（ps で誰でも見える）に載らない。
		args = append(args, "-e", e)
	}
	for _, p := range s.Ports {
		args = append(args, "-p", p.Publish())
	}
	return append(args, "-w", s.ContainerPath, s.Image)
}

// ExecArgs は docker exec の引数を返す。
//
// env は追加で渡す "NAME=VALUE"（sigil check の NO_COLOR=1 など）。秘密の値は決して入れないこと
// （コマンドラインは ps で見える）。
func ExecArgs(name, workdir string, tty bool, env []string, cmd []string) []string {
	flag := "-i"
	if tty {
		flag = "-it"
	}
	args := []string{
		"exec", flag,
		// cmux（Ghostty 系）の独自の端末情報はコンテナ内にないので、どこにでもある値に固定する
		"-e", "TERM=xterm-256color",
		"-e", "COLORTERM=truecolor",
	}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	args = append(args, "-w", workdir, name)
	return append(args, cmd...)
}

// BuildArgs は docker build の引数を返す。
// UID / GID をホストと合わせ、マウントしたファイルの所有者がずれないようにする。
//
// イメージのツールは「ビルドの時点の最新版」にする方針なので、docker のキャッシュで
// 古い版が使い回されないようにする（issue #16）。
//   - --pull: 手元にある土台のイメージ（node:lts-trixie-slim など）も取り直す。
//   - SIGIL_REFRESH: 毎回違う値（refresh。ビルドした時刻）を渡す。Dockerfile では
//     ツールを取ってくる手順の前で宣言しているので、そこから後ろのレイヤーは毎回作り直される。
//
// extra（利用者の引数）はこれらより後ろに置く。docker は同じ指定が重なると後ろを使うので、
// `--pull=false` や `--build-arg SIGIL_REFRESH=...` で上書きできる。
func BuildArgs(image string, uid, gid int, refresh string, extra []string, contextDir string) []string {
	args := []string{
		"build",
		"--pull",
		"--build-arg", "USER_UID=" + strconv.Itoa(uid),
		"--build-arg", "USER_GID=" + strconv.Itoa(gid),
		"--build-arg", "SIGIL_REFRESH=" + refresh,
		"-t", image,
	}
	args = append(args, extra...)
	return append(args, contextDir)
}

// LsRowsArgs は、sigil ls を飾って出すときの docker ps の引数を返す（タブ区切りで読む）。
func LsRowsArgs() []string {
	return []string{"ps", "-a", "--filter", "label=" + ProjectLabel,
		"--format", "{{.Names}}\t{{.State}}\t{{.Status}}\t{{.Label \"" + ProjectLabel + "\"}}"}
}

// LsRow は sigil ls の 1 行。
type LsRow struct {
	Name, State, Status, Project string
}

// ParseLs は LsRowsArgs の出力を読む。形の合わない行は飛ばす。
func ParseLs(out string) []LsRow {
	var rows []LsRow
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 4 {
			continue
		}
		rows = append(rows, LsRow{Name: f[0], State: f[1], Status: f[2], Project: f[3]})
	}
	return rows
}

// LsArgs は sigil ls の docker ps の引数を返す。
func LsArgs() []string {
	return []string{"ps", "-a", "--filter", "label=" + ProjectLabel,
		"--format", "table {{.Names}}\t{{.Status}}\t{{.Label \"" + ProjectLabel + "\"}}"}
}
