package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/FrontWorksDev/sigil/internal/approval"
	"github.com/FrontWorksDev/sigil/internal/config"
	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/project"
	"github.com/FrontWorksDev/sigil/internal/secret"
	"github.com/FrontWorksDev/sigil/internal/ui"
)

// ensureContainer はコンテナを用意する。op run に置き換えたときは replaced = true。
func ensureContainer(d Deps, u *ui.UI, client docker.Client, p project.Project, home string, dd dirs, args []string) (replaced bool, err error) {
	ci, err := client.Info(p.ContainerName)
	if err != nil {
		return false, lore("領域の様子を確かめられません", err)
	}
	// 手動の git 操作の危険を知らせる（25 章）。承認の画面や演出より前に出す
	warnManualGit(d, client, p, home, dd, ci)
	if ci.State != docker.Missing {
		// 既存のコンテナには、作成時に渡したものが使われる。設定の読み込みや承認はしない。
		return false, useExisting(d, u, client, p, ci, home, dd)
	}

	s, err := loadSettings(p, home, dd)
	if err != nil {
		return false, lore("契約の書を読み解けません", err)
	}

	// op run から起動し直された側（inner）では、確認も op run もしない（無限ループ防止）。
	// ただし承認記録の照合は inner でも行う。SIGIL_INNER を外から設定されても、承認を回避できないように。
	_, inner := d.LookupEnv(secret.InnerEnv)
	if !inner {
		for _, w := range s.warnings {
			fmt.Fprintf(d.Stderr, "sigil: %s\n", w)
		}
	}
	// 確認は op run より前に行う。1Password のロックを解除する前に、何を渡すかを見せるため。
	if err := approve(d, approval.Store{Dir: filepath.Join(dd.state, "approved")}, p, s, !inner); err != nil {
		return false, err
	}
	if !inner && s.needsOp() {
		opPath, err := d.LookPath("op")
		if err != nil {
			info(d, "注意: op が見つからないので、禁書庫を開けません。op:// の参照は読み込みません")
		} else {
			self, err := d.Executable()
			if err != nil {
				return false, err
			}
			files, tmpDir, err := s.writeOpFiles()
			if err != nil {
				return false, err
			}
			info(d, "禁書庫から召喚します")
			env := append(d.Environ(), secret.InnerEnv+"=1")
			if tmpDir != "" {
				env = append(env, opTempEnv+"="+tmpDir)
			}
			// op run に置き換える前にも、端末を元に戻す（承認の画面のあとなので、念のため）
			u.Restore()
			if err := d.Exec(opPath, secret.Argv(self, files, args), env); err != nil {
				if tmpDir != "" {
					os.RemoveAll(tmpDir)
				}
				return false, loref("禁書庫を開けませんでした", "op run を起動できませんでした: %w", err)
			}
			return true, nil
		}
	}

	image := imageName(d)
	if !client.ImageExists(image) {
		return false, loref("紋章がありません", "イメージ %s がありません。先に sigil build を実行してください", image)
	}
	// .git は、本物のフォルダかファイルのときだけ読み取り専用でマウントする。docker は -v のホスト側の
	// シンボリックリンクをたどるので、リンクをマウントすると、リンク先（~/.ssh など）がコンテナから読める。
	// リンクの .git は、プロジェクトの特定でも使わず、そのときに注意を出している（resolveWorkspace）
	hasGit := project.PlainGit(p.Root)
	if _, err := os.Lstat(filepath.Join(p.Root, ".git")); err != nil {
		info(d, "注意: .git がありません。リポジトリはホスト側で git init / clone してください")
	}
	nvim, nvimErr := os.Stat(filepath.Join(home, ".config", "nvim"))

	// キーチェーンは、承認と op run のあと、演出を始める前に読む。
	// 解錠のダイアログを待つあいだに魔法陣を描かないため（17 章の刻印と同じ考え方）。
	kcValues, kcSkipped, err := readKeychain(d, s, home)
	if err != nil {
		return false, err
	}
	fromKeychain := map[string]bool{}
	for _, e := range s.plan.Keychain {
		fromKeychain[e.Name] = true
	}

	// 全体の secrets.env の op:// の値が環境に入るのは、op run を経由し、そのとき secrets.env を渡した
	// （op:// を含む。writeOpFiles）ときだけ。それ以外で LookupEnv を見ると、全体の値ではなく
	// ホストのシェルの値になってしまう（#25 の最終レビュー、issue #27）
	globalLoaded := inner && s.globalHasOp()
	globalOp := map[string]bool{}
	for _, e := range s.globalEntries {
		// キーチェーンから読むと決めた名前（全体に同じ名前を keychain:// でも書いたもの）は除く。
		// inner でもキーチェーンの値が op run の値より後に足されて勝つので、op のない端末でも
		// キーチェーンの値を渡し、端末によって結果が変わらないようにする（/code-review の指摘）
		if e.Scheme == secret.Op && !fromKeychain[e.Name] {
			globalOp[e.Name] = true
		}
	}

	// ro は docker run の直前にも解決し直し、承認したものと比べる。承認からここまでには op run や
	// キーチェーンのダイアログが入り、長く空くことがある。その間に、パスの途中のフォルダを
	// シンボリックリンクに差し替えられて（別のプロジェクトのコンテナなど）、承認していない場所を
	// マウントさせられないようにするため（20 章）
	if err := recheckMounts(s); err != nil {
		return false, err
	}

	// 神託（Claude Code の共通の設定）を確かめる（22 章）。ボリュームを作る前に行い、渡せないときは何も作らない。
	// docker run の直前に確かめるのは、ro と同じく、確かめてから渡すまでの間を短くするため
	claudeDir := filepath.Join(dd.config, "claude")
	claudeShared, claudeWarnings, err := project.ResolveClaudeShared(claudeDir, home, dd.config, dd.state)
	if err != nil {
		return false, loref("神託が届きません", "%s を Claude Code の共通の設定として渡せません（%w）", ui.EscapeLine(claudeDir), err)
	}
	for _, w := range claudeWarnings {
		info(d, "注意: 神託の %s はハードリンクです。リンク先の中身も全コンテナから読めます", ui.EscapeLine(w))
	}

	cfg := config.Merge(s.projCfg, s.globalCfg)
	var envs []string
	passWaka := false
	for _, name := range cfg.Envs {
		if globalOp[name] && !globalLoaded {
			// 全体の secrets.env の op:// から読むと決めた名前（プロジェクトの .env の参照が負けた名前を含む）は、
			// その値を読み込めていなければ渡さない。LookupEnv は見ない（ホストのシェルの、
			// 権限の広いトークンが、利用者の意図に反して代わりに渡らないように）。
			// 全体の keychain:// の名前は、下のキーチェーンの扱いになる。
			info(d, "注意: %s は全体の secrets.env から読み込むはずでしたが、読み込めなかったので渡しません", name)
			continue
		}
		if fromKeychain[name] {
			// キーチェーンから読むと決めた名前は、読めた値があるときだけ渡す。LookupEnv は見ない。
			// 読めなかったときに、ホストのシェルの（権限の広い）トークンや、op run が入れた
			// keychain://... の文字列が代わりに渡らないように。
			// 読まなかった（kcSkipped）ときの注意は readKeychain が出している。
			if _, ok := kcValues[name]; !ok || kcSkipped[name] {
				continue
			}
		} else if _, ok := d.LookupEnv(name); !ok {
			// 空文字で設定されているものは「設定されている」とみなして渡す
			info(d, "注意: 持ち込むもの %s がホスト側で設定されていないので、渡しません", name)
			continue
		}
		envs = append(envs, name)
		if name == "WAKATIME_API_KEY" {
			passWaka = true
		}
	}
	// 値は docker のコマンドの環境にだけ入れる（引数は -e NAME のまま）。順は plan の順
	var secretEnv []string
	for _, e := range s.plan.Keychain {
		if v, ok := kcValues[e.Name]; ok {
			secretEnv = append(secretEnv, e.Name+"="+v)
		}
	}

	// プロジェクトごとのボリュームを用意する（設計書 21 章）。ラベルの違うものは、このコンテナに渡さない。
	// 承認と op run のあとに行い、承認を断ったプロジェクトのボリュームを残さない。さらにキーチェーンの
	// ダイアログのあと、docker run の直前に行う。確かめてから docker run までのあいだに、別のペインの
	// sigil purge がボリュームを消すと、docker run -v がラベルなしで作り直してしまうため（間を短くする）
	if err := client.EnsureVolumes(p.ContainerName, p.Root); err != nil {
		var fe *docker.ForeignVolumeError
		if errors.As(err, &fe) {
			// 文は docker.ForeignVolumeError の 1 か所に置き、表示する名前だけをエスケープする
			return false, loref("領域の残響が別のものと混ざっています", "%s",
				(&docker.ForeignVolumeError{Name: ui.EscapeLine(fe.Name)}).Error())
		}
		return false, lore("領域の様子を確かめられません", err)
	}
	// プロジェクトごとのネットワークを用意する（設計書 26 章）。ボリュームと同じ理由で docker run の直前に行い、
	// ラベルの違うもの（別のプロジェクトのものなど）にはつながない。つなぐと、そのプロジェクトのコンテナの
	// 公開していないポートに届いてしまう
	if err := client.EnsureNetwork(p.ContainerName, p.Root); err != nil {
		var fe *docker.ForeignNetworkError
		if errors.As(err, &fe) {
			return false, loref("領域の結界が別のものと混ざっています", "%s",
				(&docker.ForeignNetworkError{Name: ui.EscapeLine(fe.Name)}).Error())
		}
		var ce *docker.NetworkCreateError
		if errors.As(err, &ce) {
			// docker の標準エラー（アドレスの枠を使い切ったなど）を含みうるので、端末の制御文字をエスケープして見せる
			// （改行は残し、printError が字下げする）
			return false, loref("領域の結界を張れません", "%s", ui.Escape(err.Error()))
		}
		// docker に問い合わせられない・ラベルを読めないときは、ボリュームと同じ見出しにする
		// （ネットワークやアドレスの問題だと思わせないため）
		return false, lore("領域の様子を確かめられません", err)
	}

	spec := docker.RunSpec{
		Name:          p.ContainerName,
		ProjectRoot:   p.Root,
		ContainerPath: p.ContainerPath,
		Home:          home,
		Image:         image,
		HasGit:        hasGit,
		HasNvimConfig: nvimErr == nil && nvim.IsDir(),
		Envs:          envs,
		Ports:         cfg.Ports,
		SecretEnv:     secretEnv,
		ReadOnly:      s.mounts,
		ClaudeShared:  claudeShared,
	}
	if u.Fancy() {
		u.Banner()
	} else {
		info(d, "領域 %s を展開します", p.ContainerName)
	}
	// 段階のうち、最後以外は、ここまでに済んでいる（待ち時間を足さないため、実際の処理に合わせる）
	stages := []ui.Stage{
		{Label: "契約を読み解く", Note: ".sigil / .env", State: ui.Done},
		summonStage(inner, len(kcValues) > 0),
		{Label: "禁忌の扉を閉ざす", Note: "~/.ssh ~/.aws docker.sock", State: ui.Done},
		{Label: "権能を剥奪する", Note: "cap-drop=ALL", State: ui.Done},
		{Label: "結界を張る", Note: "no-new-privileges", State: ui.Done},
		{Label: "領域を展開する", Note: p.ContainerName},
	}
	var wakaErr error
	// docker run を裏で動かし、終わるまで魔法陣を描き続ける。docker の標準エラーは、
	// 描画中はためておき、描き終えてから出す（Plain のときはそのまま流れる）。
	err = u.Ritual("⟡ 領域展開", ui.Sanitize(filepath.Base(p.Root)), stages, func(stderr io.Writer) error {
		c := client
		c.Stderr = stderr
		if err := c.Create(spec); err != nil {
			return err
		}
		if passWaka {
			wakaErr = c.SetupWakaTime(p.ContainerName)
		}
		return nil
	})
	if err != nil {
		// cmux でペインを同時に開くと、別のペインが先に同じ名前で作っていることがある。
		// そのときは失敗とせず、そのコンテナを使う。
		if ci, ierr := client.Info(p.ContainerName); ierr == nil && ci.State != docker.Missing {
			info(d, "別のペインで展開された領域 %s に入ります", p.ContainerName)
			return false, useExisting(d, u, client, p, ci, home, dd)
		}
		return false, loref("領域を展開できませんでした", "コンテナ %s を作成できませんでした: %w", p.ContainerName, err)
	}
	// wakaErr は Ritual が work の終わりを待ってから戻るので、ここで読んでよい
	if wakaErr != nil {
		info(d, "注意: WakaTime の設定を書けませんでした: %s", wakaErr)
	}
	if u.Fancy() {
		lines := []string{"領域 " + u.Bold(ui.Sanitize(filepath.Base(p.Root))) + " は展開されました"}
		for _, port := range cfg.Ports {
			lines = append(lines, u.Dim("門  127.0.0.1:"+port.Host+" → "+port.Container))
		}
		lines = append(lines, u.Accent("鍵は外界に。コードは領域の中に。"))
		u.Box(lines...)
		u.Entering()
	}
	return false, nil
}

// useExisting は既存のコンテナを使えるようにする。古い layout ならエラー、停止中なら起動する。
// 演出は 1 行だけにし、待ち時間は足さない（停止中なら docker start の間だけスピナーを回す）。
func useExisting(d Deps, u *ui.UI, client docker.Client, p project.Project, ci docker.Info, home string, dd dirs) error {
	if err := checkExistingContainer(ci, p); err != nil {
		return err
	}
	hintNoClaudeShared(d, ci, home, dd)
	if ci.State == docker.Stopped {
		// docker start は ro のマウント元を解決し直すので、作成時から差し替えられていないかを先に確かめる
		if err := verifyExistingMounts(client, p, home, dd); err != nil {
			return err
		}
		// 神託のマウント元も同じく解決し直される（22 章）
		if err := verifyExistingClaudeShared(p, ci.ClaudeShared, home, dd); err != nil {
			return err
		}
		err := u.Spin("領域を再展開する  "+p.ContainerName, func(stderr io.Writer) error {
			c := client
			c.Stderr = stderr
			return c.Start(p.ContainerName)
		})
		if err != nil {
			// 停止中のコンテナだけがつながったネットワークは、docker network prune などで消されうる。
			// 消されたネットワークを指すコンテナは、作り直さないと起動できないので、そう案内する（26 章）
			if exists, nerr := client.NetworkExists(docker.NetworkName(p.ContainerName)); nerr == nil && !exists {
				return loref("領域を再展開できませんでした", "%s の結界（ネットワーク %s）が消されています。sigil stop してから、もう一度実行してください",
					p.ContainerName, docker.NetworkName(p.ContainerName))
			}
			return loref("領域を再展開できませんでした", "%s を起動できませんでした: %w", p.ContainerName, err)
		}
	}
	u.Enter(filepath.Base(p.Root))
	return nil
}

// checkExistingContainer は、既存のコンテナに入る（またはフックを実行する）前に、今の sigil の配置で
// 作られたものかを確かめる。どちらも docker ps で読んだもので確かめ、docker を呼び足さない。
//   - layout が古い: 今は分けた共有のボリューム（sigil-claude など）がマウントされたままのことがある（21〜23 章）。
//     layout 5 までは既定の bridge にいて、ほかのプロジェクトのコンテナと互いに届く（26 章）。
//   - プロジェクトごとのネットワーク以外にもつながっている: ホストで docker network connect されたなど。
//     既定の bridge や別のプロジェクトのネットワークにいると、公開していないポートに互いに届く（26 章）。
//
// 既存のコンテナのマウントやネットワークは、作り直さないと元に戻せないので、sigil stop を案内する。
func checkExistingContainer(ci docker.Info, p project.Project) error {
	if ci.Layout != docker.LayoutVersion {
		return loref("旧き紋章の領域です", "%s は古い sigil で作られています。sigil stop してから、もう一度実行してください", p.ContainerName)
	}
	if !ci.OnlyProjectNetwork(p.ContainerName) {
		// ネットワークの名前は、ホストで誰かが作ったものでありうるので、表示の前にエスケープする
		return loref("領域の結界が乱れています", "%s は、このプロジェクトのネットワーク %s 以外にもつながっています（%s）。sigil stop してから、もう一度実行してください",
			p.ContainerName, docker.NetworkName(p.ContainerName), ui.EscapeLine(ci.Networks))
	}
	return nil
}

// hintNoClaudeShared は、神託のフォルダがあるのに、神託なしで作られたコンテナに入るときに知らせる。
// 既存のコンテナのマウントは変えられないので、作り直してもらうしかない。ラベルは docker ps で読んだもの
// （入るたびに docker を呼び足さない）。作り直しても渡せない（作成時の確かめが通らない）なら勧めない。
// 神託のフォルダは小さいので、入るたびに確かめても重くない。
func hintNoClaudeShared(d Deps, ci docker.Info, home string, dd dirs) {
	if ci.ClaudeShared != "" {
		return
	}
	resolved, _, err := project.ResolveClaudeShared(filepath.Join(dd.config, "claude"), home, dd.config, dd.state)
	if err != nil || resolved == "" {
		return
	}
	info(d, "注意: この領域は神託なしで展開されています。使うときは sigil stop してから入り直してください")
}

// verifyExistingClaudeShared は、停止中のコンテナを起動する前に、作成時に渡した神託のフォルダ（ラベル sigil.claude）が、
// リンクに差し替えられたりしていないかを確かめる（22 章）。差し替えられていれば、ホストの ~/.claude などが見えてしまうので起動しない。
func verifyExistingClaudeShared(p project.Project, path, home string, dd dirs) error {
	if path == "" {
		return nil
	}
	if err := project.VerifyClaudeShared(path, home, dd.config, dd.state); err != nil {
		title := "神託を確かめられません"
		if errors.Is(err, project.ErrClaudeSharedChanged) {
			title = "神託が歪められました"
		}
		return loref(title, "%s を起動しません（%w）。sigil stop してから、もう一度実行してください", p.ContainerName, err)
	}
	return nil
}

// verifyExistingMounts は、停止中のコンテナを起動する前に、作成時に承認した ro のフォルダの場所が
// 変わっていないかを確かめる（20 章「既存のコンテナ」）。変わっていれば起動しない。
// 既存のコンテナのマウントは変えられないので、作り直し（sigil stop）を案内する。
func verifyExistingMounts(client docker.Client, p project.Project, home string, dd dirs) error {
	ms, err := client.ReadOnlyMounts(p.ContainerName)
	if err != nil {
		return loref("写本の在り処を確かめられません", "%w", err)
	}
	// 守る場所は、作成時（loadSettings の MountInput）と同じものを渡す
	if err := project.VerifyMounts(ms, home, dd.config, dd.state); err != nil {
		title := "写本の在り処を確かめられません"
		if errors.Is(err, project.ErrMountChanged) {
			title = "写本が書き換えられました"
		}
		return loref(title, "%s を起動しません（%w）。sigil stop してから、もう一度実行してください", p.ContainerName, err)
	}
	return nil
}
