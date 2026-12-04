package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/approval"
	"github.com/FrontWorksDev/sigil/internal/config"
	"github.com/FrontWorksDev/sigil/internal/project"
	"github.com/FrontWorksDev/sigil/internal/secret"
)

// dirs は sigil の設定と状態のフォルダ。
type dirs struct {
	config string // $XDG_CONFIG_HOME/sigil
	state  string // $XDG_STATE_HOME/sigil
}

func newDirs(d Deps, home string) dirs {
	return dirs{
		config: filepath.Join(xdgDir(d, "XDG_CONFIG_HOME", filepath.Join(home, ".config")), "sigil"),
		state:  filepath.Join(xdgDir(d, "XDG_STATE_HOME", filepath.Join(home, ".local", "state")), "sigil"),
	}
}

// xdgDir は XDG の環境変数を、絶対パスのときだけ使う（空や相対パスなら def。XDG Base Directory の仕様と同じ）。
// 相対パスはカレントディレクトリ（プロジェクトの中）が基準になり、全体設定・承認記録・神託（22 章）を、
// コンテナが書き込めるプロジェクトの中から読んでしまうため（設計書 6 章）。
func xdgDir(d Deps, key, def string) string {
	if v := lookup(d, key, def); filepath.IsAbs(v) {
		return v
	}
	return def
}

// settings は、コンテナを作るときに読む設定一式。
type settings struct {
	sigilPath string
	sigil     []byte // プロジェクトの .sigil（なければ nil）
	projCfg   config.Config
	globalCfg config.Config

	envPath string
	// projEntries は、.env のうち、1Password・キーチェーンから読み込む名前と参照（確かめたもの。.env の順）。
	// 優先順位を決める前のもので、承認の画面とハッシュに使う。
	projEntries []secret.Entry
	// approvalEnv は、projEntries から作った承認の対象（なければ nil）。
	// 1Password の組だけのときは、改修前の op run の env ファイルと同じバイト列になり、既存の承認記録が使える。
	approvalEnv []byte
	// plan は、名前ごとに、全体の secrets.env とプロジェクトの .env のどちらから読むかを決めたもの。
	plan secret.Plan
	// opEnv は、plan で勝ったプロジェクトの 1Password の組から作った、op run に渡す env ファイルの中身（なければ nil）。
	opEnv    []byte
	warnings []string

	secrets       []byte         // 全体の secrets.env（なければ nil）
	globalEntries []secret.Entry // secrets.env の全行（参照だけ。生の値の行はエラーにしている）
	secretsPth    string

	// mounts は、.sigil の ro を確かめて解決したもの（20 章）。承認のハッシュと docker run の両方に使う。
	mounts []project.Mount
	// mountInput は、docker run の直前に解決し直すための入力。
	mountInput project.MountInput
}

// loadSettings は設定を読み、.env から 1Password・キーチェーンで読み込む名前と参照を選ぶ。
//
// op run は env ファイルの行をすべて、起動し直した sigil 自身の環境変数にする。
// 利用者の .env をそのまま渡すと、DOCKER_HOST や PATH を書かれたときに、sigil が攻撃者の
// docker に秘密を送ったり、偽の docker を実行したりしてしまう。そこで .env からは、
// 設定（.sigil / 全体設定）で列挙した名前で、制御用ではなく、値が op:// 参照のものだけを選び、
// それだけで作り直した env ファイルを op run に渡す（RenderEnv）。
// keychain:// 参照も同じ規則で選ぶ（列挙していない名前のために、キーチェーンの解錠を求めないため。
// 制御用の名前に、キーチェーンの値を入れさせないため）。
// 参照ではない行（VITE_API_URL などのアプリの設定）は、アプリがコンテナ内で .env を直接読むので、sigil は扱わない。
func loadSettings(p project.Project, home string, dd dirs) (settings, error) {
	s := settings{
		sigilPath:  filepath.Join(p.Root, ".sigil"),
		envPath:    filepath.Join(p.Root, ".env"),
		secretsPth: filepath.Join(dd.config, "secrets.env"),
	}
	var err error
	// プロジェクトの中のファイルは、リポジトリやコンテナが自由に作れるので、シンボリックリンクを拒否する
	if s.sigil, _, err = config.ReadFile(s.sigilPath, true); err != nil {
		return s, err
	}
	if s.sigil == nil {
		// 改名前の .devbox だけがあると、黙って無視すれば渡すはずの環境変数やポートが渡らず、
		// 気づきにくいので、止めて知らせる
		// 通常のファイルのときだけにする。Jetify Devbox などは .devbox/ というフォルダを作るため
		legacy := filepath.Join(p.Root, ".devbox")
		if fi, err := os.Lstat(legacy); err == nil && fi.Mode().IsRegular() {
			return s, loref("旧き契約の書が残っています", "%s があります。dev は sigil に改名したので、.sigil に名前を変えてください（mv .devbox .sigil）", legacy)
		}
	}
	// 改名前の全体設定だけがあると、WakaTime のキーなどが黙って渡らなくなるので、止めて知らせる
	if _, err := os.Lstat(dd.config); errors.Is(err, fs.ErrNotExist) {
		legacy := filepath.Join(filepath.Dir(dd.config), "devbox")
		if _, err := os.Lstat(legacy); err == nil {
			return s, loref("旧き契約の書が残っています", "改名前の全体設定 %s があります。%s に移してください（mv %s %s、そのうえで中の devbox を config に名前を変える）",
				legacy, dd.config, legacy, dd.config)
		}
	}
	if s.sigil != nil {
		// 承認の画面に出す内容と、記録するハッシュを、同じ読み込みから作る
		if s.projCfg, err = config.ParseProject(s.sigilPath, bytes.NewReader(s.sigil)); err != nil {
			return s, err
		}
	}
	if s.globalCfg, _, err = config.Load(filepath.Join(dd.config, "config")); err != nil {
		return s, err
	}
	env, _, err := config.ReadFile(s.envPath, true)
	if err != nil {
		return s, err
	}
	if s.secrets, _, err = config.ReadFile(s.secretsPth, false); err != nil {
		return s, err
	}

	listed := map[string]bool{}
	for _, n := range config.Merge(s.projCfg, s.globalCfg).Envs {
		listed[n] = true
	}
	if env != nil {
		entries, err := secret.ParseEnv(s.envPath, env)
		if err != nil {
			return s, err
		}
		for _, e := range entries {
			switch {
			case e.Scheme == secret.None:
				// アプリの設定。sigil は扱わない
			case config.Denied(e.Name):
				s.warnings = append(s.warnings, fmt.Sprintf("注意: .env の %s は渡せない名前なので、禁書庫から読み込みません", e.Name))
			case !listed[e.Name]:
				s.warnings = append(s.warnings, fmt.Sprintf("注意: .env の %s は .sigil にも全体設定にも列挙されていないので、禁書庫から読み込みません", e.Name))
			default:
				s.projEntries = append(s.projEntries, e)
			}
		}
		// 承認の対象は、優先順位を決める前の組から作る。全体の secrets.env を編集しただけで、
		// プロジェクトの承認が変わらないように
		s.approvalEnv = secret.RenderEnv(s.projEntries)
	}
	if s.secrets != nil {
		// 全体の secrets.env はホストのファイルだが、制御用の名前は同じ理由で拒否する。
		// 生の値の行もエラーにする（issue #27。ParseSecrets）
		if s.globalEntries, err = secret.ParseSecrets(s.secretsPth, s.secrets); err != nil {
			return s, err
		}
		for _, e := range s.globalEntries {
			if config.Denied(e.Name) {
				return s, loref("禁書庫の目録に、書けない名前があります", "%s: %s は書けません（sigil や docker の動作を変えられるため）", s.secretsPth, e.Name)
			}
		}
	}
	// 全体の secrets.env に同じ名前があれば、そちらを使う。op run に渡すプロジェクトの分は、勝った組だけにする
	s.plan = secret.MakePlan(s.projEntries, s.globalEntries, listed)
	s.opEnv = secret.RenderEnv(s.plan.OpProject)

	// ro は承認より前に確かめる。承認の画面に、実際にマウントする（解決した）パスを見せるため
	s.mountInput = project.MountInput{
		SigilPath: s.sigilPath, ReadOnly: s.projCfg.ReadOnly,
		GlobalPath: filepath.Join(dd.config, "config"), Roots: s.globalCfg.ReadOnlyRoots,
		Project: p, Home: home, Extra: []string{dd.config, dd.state},
	}
	if s.mounts, err = project.ResolveMounts(s.mountInput); err != nil {
		return s, loref("写本の在り処を確かめられません", "%w", err)
	}
	return s, nil
}

const (
	// opTempPrefix は、op run に渡す env ファイルを置く一時フォルダの名前の接頭辞。
	opTempPrefix = "sigil-op-"
	// opTempEnv は、その一時フォルダの場所を、起動し直した側に伝える環境変数（消すため）。
	// .sigil / .env では渡せない名前にしてある（config.Denied）。
	opTempEnv = "SIGIL_OP_TMP"
)

// needsOp は、op run で読み込むものがあるかを返す。
func (s settings) needsOp() bool {
	return s.opEnv != nil || s.globalHasOp()
}

// globalHasOp は、全体の secrets.env に op:// の参照の行があるかを返す。
// ファイルの文字列を探すのではなく、読み取った行で判断する。コメントの中の op:// で op run を起動したり、
// inner で全体の値を読み込めたとみなしたりしないため（/code-review の指摘、issue #27）。
// op run に secrets.env を渡すか（writeOpFiles）と、inner で読み込めたとみなすか（globalLoaded）は、
// 必ずこれで判断し、同じ解釈にそろえる。
func (s settings) globalHasOp() bool {
	for _, e := range s.globalEntries {
		if e.Scheme == secret.Op {
			return true
		}
	}
	return false
}

// writeOpFiles は op run に渡すファイルを、プロジェクト → 全体の順で返す。
// op run は後のファイルを優先するので、プロジェクトの .env で全体のシークレットを上書きされないようにするため。
//
// プロジェクトの分は、確かめた組のうち全体の secrets.env に負けなかったものだけで作り直し、本人だけが読める一時フォルダに置く
// （リポジトリやコンテナから差し替えられないように）。tmpDir は、起動し直した側で消す。
func (s settings) writeOpFiles() (files []string, tmpDir string, err error) {
	if s.opEnv != nil {
		// MkdirTemp は 0700 でフォルダを作る
		tmpDir, err = os.MkdirTemp("", opTempPrefix)
		if err != nil {
			return nil, "", err
		}
		p := filepath.Join(tmpDir, "env")
		if err := os.WriteFile(p, s.opEnv, 0o600); err != nil {
			os.RemoveAll(tmpDir)
			return nil, "", err
		}
		files = append(files, p)
	}
	if s.globalHasOp() {
		files = append(files, s.secretsPth)
	}
	return files, tmpDir, nil
}

// removeOpTemp は、op run に渡すために作った一時フォルダを消す。
// 環境変数で渡された場所なので、自分が作る形（$TMPDIR/sigil-op-*）のときだけ消す。
func removeOpTemp(dir string) {
	dir = filepath.Clean(dir)
	if filepath.Dir(dir) == filepath.Clean(os.TempDir()) && strings.HasPrefix(filepath.Base(dir), opTempPrefix) {
		os.RemoveAll(dir)
	}
}

// approve は、プロジェクトの .sigil と .env が承認済みかを確かめる。
// 承認済みでなく ask のときは利用者に確認し、承認されたら記録する。ask でなければエラーにする。
// どちらのファイルもなければ、確認は要らない（全体設定はホストのファイルなので確認しない）。
//
// .env については、生の内容ではなく、1Password・キーチェーンから読み込む名前と参照の組（approvalEnv）を
// 対象にする。アプリの設定の行を変えただけで、確認し直さなくて済むように。
// キーチェーンの参照しかない .env でも確認を飛ばさない（.sigil がなくても、全体設定で列挙した名前の
// 参照先を、リポジトリが勝手に選べてしまうため）。
func approve(d Deps, store approval.Store, p project.Project, s settings, ask bool) error {
	// ro は .sigil にしか書けないので、s.sigil がなければ mounts もない
	if s.sigil == nil && s.approvalEnv == nil {
		return nil
	}
	sum := approval.Fingerprint(s.sigil, s.approvalEnv, s.mounts...)
	if store.IsApproved(p.Key, sum) {
		return nil
	}
	var files []string
	if s.sigil != nil {
		files = append(files, s.sigilPath)
	}
	if s.approvalEnv != nil {
		files = append(files, s.envPath)
	}
	if !ask {
		if len(s.mounts) > 0 {
			// op run から起動し直された側では、直前に承認したばかりのことが多い。ファイルが同じでも、
			// ro の向きが変わっただけで一致しなくなるので、差し替えの可能性を伝える（.sigil のせいに見せない）
			return loref("契約が結ばれていません", "%s が承認されていないか、承認したあとで ro のフォルダの場所が変わりました。もう一度実行してください", strings.Join(files, " と "))
		}
		return loref("契約が結ばれていません", "%s が承認されていません", strings.Join(files, " と "))
	}
	tty, err := d.OpenTTY()
	if err != nil {
		return loref("契約を確かめられません", "%s を確認できない環境です。対話できるターミナルで実行してください", strings.Join(files, " と "))
	}
	defer tty.Close()
	if !approval.Ask(tty, newUI(d), files, s.projCfg, s.projEntries, s.plan.Overridden, s.mounts) {
		return lore("契約は結ばれませんでした", errors.New("中止しました"))
	}
	return store.Record(p.Key, sum)
}

// recheckMounts は、ro を解決し直し、承認したもの（s.mounts）と同じかを確かめる。
func recheckMounts(s settings) error {
	if len(s.mounts) == 0 {
		return nil
	}
	now, err := project.ResolveMounts(s.mountInput)
	if err != nil {
		// 消された・名前が変わったなど。差し替えられたとは限らないので、loadSettings と同じ見出しにする
		return loref("写本の在り処を確かめられません", "%w", err)
	}
	if !slices.Equal(now, s.mounts) {
		return loref("写本が書き換えられました", "承認したあとで、ro のフォルダの場所が変わりました。もう一度実行してください")
	}
	return nil
}
