# Neovim のデータと状態をプロジェクトごとにする 実装計画（issue #7 フェーズ 3）

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 全プロジェクト共有の `sigil-nvim-data`（`~/.local/share/nvim`）と `sigil-nvim-state`（`~/.local/state/nvim`）をやめ、プロジェクトごとのボリューム `<コンテナ名>-nvim-data` / `<コンテナ名>-nvim-state` にする（案 A。利用者の判断）。

**Architecture:**
- 21 章の仕組みをそのまま使う。`docker.ProjectVolumes` に 2 つ足せば、`EnsureVolumes`（ラベルの確かめ）、`sigil stop` の案内、`sigil purge` がそのまま働く。
- `RunArgs` から `sigil-nvim-*` の固定のマウントを外し、`sigil.layout` を `"5"` に上げる。
- プラグインの版は、ホストの `~/.config/nvim/lazy-lock.json`（すでに `:ro` でマウント済み）で固定される。プロジェクトごとに 1 回目のダウンロードが走るだけで、版はそろう。
- 新しいコマンド・ラベル・環境変数は足さない。

**Tech Stack:** Go 1.27.4、標準ライブラリのみ、`CGO_ENABLED=0`、docker CLI。

**Spec:** `docs/superpowers/specs/2026-11-19-dev-cli-design.md` に、Task 2 で 23 章を足す。21 章（ボリュームの仕組み）と 22 章（受け入れるリスク）を前提にする。

## Global Constraints

- 外部モジュール禁止、cgo 禁止。`make check`（test + vet + gofmt）が通ること。
- メッセージ・エラーは日本語で `sigil: ` から始める（`lore` / `loref`）。表示する名前は `ui.EscapeLine` を通す。
- コメントは日本語で「なぜ」を書く。
- ボリューム: `<コンテナ名>-nvim-data` → `/home/dev/.local/share/nvim`、`<コンテナ名>-nvim-state` → `/home/dev/.local/state/nvim`。`ProjectVolumes` の順は `-cache`、`-go`、`-cargo`、`-claude`、`-nvim-data`、`-nvim-state`。
- `sigil-nvim-data` / `sigil-nvim-state` は `docker run` に渡さない。sigil から消さない・中身を移さない。
- `docker.LayoutVersion` は `"5"`。
- `image/Dockerfile` に `ENV` は足さない。
- 実機の確認は `sigil:dev-test` と一時フォルダだけ。既存の `sigil-*` のコンテナ・ボリューム、`sigil:latest` に触れない。試しで作るボリュームは `nvimspike-` で始め、終わったら消す。sigil の実行には `PATH=/usr/local/bin:/usr/bin:/bin` を付ける。`/dev/tty` が要るもの（`sigil purge`、Neovim の画面）は、利用者に cmux のペインで実行してもらう。
- ホストの `~/.config/nvim` は読むだけ（マウントも `:ro`）。書き換えない。
- コミットはユーザーに確認してから。

## Review Focus

- layout 4 の既存のコンテナで入る: 作り直しの案内が出て、`docker run` も `docker start` もしない（Task 3 の `TestRunArgsLayout5` と、既存の layout の判定のテストが `LayoutVersion` を見ていること）。
- 同じ名前でラベルのない `<コンテナ名>-nvim-data` がある: エラーで、`docker run` を呼ばない（Task 3 の `TestEnsureVolumesForeignNvim`）。
- `-nvim-*` のボリュームだけが残っている状態で `sigil stop` / `sigil purge`: stop は案内を出し、purge はそれだけを消す（Task 3 の `TestStopHintsNvimOnly`、`TestPurgeNvimOnly`）。
- layout 4 のコンテナで `sigil commit`: フックを実行しない（既存の `commit_hooks.go` の判定が `LayoutVersion` を見ているので、Task 3 で既存のテストが通ることを確かめる）。
- イメージの `~/.local/share/nvim` / `~/.local/state/nvim` に何かが入っている: 新しいボリュームに写り、全プロジェクトに同じものが入る（Task 1 と Task 4 の実機で、空であることを確かめる）。

---

### Task 1: 実機で試す（コードは変えない）

案 A の前提と手間を、実装の前に確かめる。結果は Task 2 の設計書に書く。

**Files:**
- Create: なし（結果のメモは scratchpad に置き、Task 2 で設計書に移す）

- [ ] **Step 1: 検証用のイメージを用意する**

Run: `CGO_ENABLED=0 go build -trimpath -o bin/sigil . && PATH=/usr/local/bin:/usr/bin:/bin SIGIL_IMAGE=sigil:dev-test ./bin/sigil build`
Expected: `sigil:dev-test` ができる（すでにあり、Dockerfile が変わっていなければ省いてよい）。

- [ ] **Step 2: イメージの nvim の置き場所が空であることを確かめる**

Run: `docker run --rm --entrypoint sh sigil:dev-test -c 'find /home/dev/.local/share/nvim /home/dev/.local/state/nvim -mindepth 1 | head; stat -c "%U %a %n" /home/dev/.local/share/nvim /home/dev/.local/state/nvim'`
Expected: `find` は何も出さない。どちらも `dev` の所有。

- [ ] **Step 3: 1 回目の起動にかかる時間と大きさを測る**

`nvimspike-data` / `nvimspike-state` を作り、ホストの `~/.config/nvim` を `:ro`、`--cap-drop=ALL --security-opt=no-new-privileges` で、`sigil:dev-test` の `nvim --headless "+Lazy! restore" +qa` を `time` で測る。続けて同じボリュームで、LazyVim の mason の `ensure_installed` が終わるまで（`nvim --headless "+MasonToolsInstallSync" +qa` があればそれ、なければ `+sleep 120` などで待つ）を測る。最後に `docker run --rm -v nvimspike-data:/d sigil:dev-test du -sh /d/lazy /d/mason /d/lazy-rocks`。
Expected: 時間と大きさを記録する。2 回目の起動（同じボリューム）がふだんと同じ速さであること。

- [ ] **Step 4: `lazy-lock.json` が書けないときの挙動を見る**

同じボリュームで `nvim --headless "+Lazy! update" +qa` を実行し、エラーの出方と、プラグインが lock と違う版に動いたかを確かめる（`git -C /home/dev/.local/share/nvim/lazy/<名前> rev-parse HEAD` と lock を比べる）。
Expected: 結果を記録する。lock より新しくなるなら、README に「更新はホストの Neovim で行い、コンテナでは `:Lazy restore`」と書く。

- [ ] **Step 5: 案 B を捨てる根拠を残す**

`nvimspike-data` の `lazy/` を別のボリュームから `:ro` で重ねて `nvim --headless +qa` を実行し、起動するか・何が書き込みに失敗するかを記録する（案 B を採らなかった理由として、設計書の「考えた方法」に書く）。

- [ ] **Step 6: 片付ける**

Run: `docker volume rm nvimspike-data nvimspike-state`（Step 5 で作ったものも）
Expected: 自分が作った `nvimspike-*` だけが消える。`docker volume ls` に `sigil-*` が残っている。

---

### Task 2: 設計書に 23 章を足し、脅威を洗い出す

**Files:**
- Modify: `docs/superpowers/specs/2026-11-19-dev-cli-design.md`（22 章の後ろに 23 章、決定事項に行を足す。8 章の `docker run` の引数、11 章の `sigil check` の絶対パスの理由、21 章「やらないこと」「sigil-check」「受け入れるリスク」、22 章「受け入れるリスク」の、今の状態の記述）

- [ ] **Step 1: 23 章「Neovim のデータと状態をプロジェクトごとにする（issue #7 フェーズ 3）」を書く**

21・22 章と同じ見出しで書く。入れること:
- 目的: プラグイン本体・mason の実行ファイル・lazy-rocks の `.so` がほかのプロジェクトで実行される（完全性）、shada・undo・swap が読める（機密性）。22 章の「受け入れるリスク」の、`~/.claude` とトークンに届く経路もここで塞がる。
- 考えた方法: 案 A（採る。利用者の判断）、案 B（採らない。Task 1 の Step 5 の結果）、共有のまま PATH を変えるなど（21 章と同じ理由で採らない）。
- ボリューム: Global Constraints のとおり。`sigil.layout=5`。
- 既存のコンテナと移行: `sigil-nvim-*` には触れない、中身を移さない（汚染も移るため）、README で `docker volume rm` してよいことを案内する。
- 受け入れるリスク: プロジェクトごとの 1 回目のダウンロードの時間とディスク（Task 1 の数字）、コンテナの中の `:Lazy update` が lock を書けないこと（Task 1 の Step 4）、プラグインそのもののサプライチェーン（ホストの lock を信頼する。今までと同じ）。共有のボリュームはなくなり、全プロジェクト共通に見えるのは神託（`:ro`）とホストの `~/.config/nvim`（`:ro`）だけになる。
- テスト・実機での検証・README: Task 3〜5 の内容。

- [ ] **Step 2: security-auditor で脅威を洗い出す**

`backend-development:backend-development-security-auditor` に、23 章と `internal/docker/args.go`・`volume.go`・`internal/app/purge.go` を渡し、この変更の脅威（移行のあいだの古いコンテナ、イメージから空のボリュームに写るもの、`~/.config/nvim` の `:ro` を通じた経路、purge の対象が増えることなど）を洗い出してもらう。

- [ ] **Step 3: 結果を決定事項に残し、必要なら章とこの計画を直す**

- [ ] **Step 4: コミット（確認してから）** `設計書: Neovim のデータと状態をプロジェクトごとにする (#7 フェーズ 3)`

---

### Task 3: `-nvim-data` / `-nvim-state` をプロジェクトごとのボリュームにする

**Files:**
- Modify: `internal/docker/volume.go`（`ProjectVolumes`）
- Modify: `internal/docker/args.go:18`（`LayoutVersion = "5"`）、`args.go:126-131`（`sigil-nvim-*` の `-v` とそのコメントを消す）
- Modify: `internal/app/app.go:562-566`（`ForeignVolumeError` の文の重複をなくす）
- Test: `internal/docker/volume_test.go`、`internal/docker/args_test.go`（layout のテストがあれば）、`internal/app/purge_test.go`、`internal/app/app_test.go`、`internal/app/mount_test.go:184`

**Interfaces:**
- Consumes: なし
- Produces: `docker.ProjectVolumes(container string) []Volume` が 6 つを返す。`docker.LayoutVersion == "5"`。

- [ ] **Step 1: 失敗するテストを書く**

```go
// internal/docker/volume_test.go
// TestProjectVolumes: want に次の 2 つを足す（順も Global Constraints のとおり）
//   {"sigil-proj-33bf5961-nvim-data", "/home/dev/.local/share/nvim"},
//   {"sigil-proj-33bf5961-nvim-state", "/home/dev/.local/state/nvim"},
// TestRunArgsPerProjectVolumes: shared に "sigil-nvim-data:", "sigil-nvim-state:" を足す。
//   want の "sigil-nvim-data:..." / "sigil-nvim-state:..." を
//   s.Name+"-nvim-data:/home/dev/.local/share/nvim"、s.Name+"-nvim-state:/home/dev/.local/state/nvim" に替える。
//   コメントの「Claude と Neovim のものはフェーズ 2・3 まで共有のまま」を消す。
// TestRunArgsLayout4 → TestRunArgsLayout5: "sigil.layout=5" がある。
// TestEnsureVolumesForeignNvim: <name>-nvim-data だけラベルなし（ほかは一致）→ *ForeignVolumeError{Name: <name>-nvim-data}。
//   docker volume create は <name>-nvim-data に対して呼ばれない。

// internal/app/purge_test.go
// volNames に n+"-nvim-data", n+"-nvim-state" を足す（TestPurgeYes などはこれで 6 つを見る）。
// e.container("running", "4") など layout を文字列で書いている所は docker.LayoutVersion にする。
// TestPurgeNvimOnly: コンテナなし、ボリュームは -nvim-data と -nvim-state だけ、tty "y\n"
//   → docker volume rm の引数が ["volume","rm",<name>-nvim-data,<name>-nvim-state]。

// internal/app/app_test.go
// TestStopHintsNvimOnly: コンテナあり、ボリュームは -nvim-state だけ → stderr に "sigil purge" の案内。
// TestEnsureForeignNvimVolumeStopsRun: <name>-nvim-data がラベルなし → 終了コード 1、
//   stderr に "領域の残響が別のものと混ざっています" と名前、docker run を呼ばない。

// internal/app/mount_test.go:184
// docker.LayoutLabel: "2" → docker.LayoutLabel: docker.LayoutVersion
```

- [ ] **Step 2: テストを走らせ、失敗を確かめる**

Run: `go test ./internal/docker/ ./internal/app/`
Expected: FAIL（`ProjectVolumes` が 4 つ、`sigil.layout=4`、`sigil-nvim-data:` を渡している）

- [ ] **Step 3: 実装する**

- `ProjectVolumes` に 2 つを足す。コメントに、共有していたときの経路（プラグイン・mason の実行ファイル・lazy-rocks の `.so` がほかのプロジェクトで実行される、shada・undo・swap が読める。23 章）を書く。
- `args.go` の `sigil-nvim-*` の `-v` 2 行と、その上の「プロジェクトをまたいで共有するもの…フェーズ 3 で分ける」のコメントを消す。`LayoutVersion = "5"`。
- `app.go` の `ForeignVolumeError` の表示は、文を書き直さず `(&docker.ForeignVolumeError{Name: ui.EscapeLine(fe.Name)}).Error()` を `loref(..., "%s", ...)` に渡す（文を 1 か所にするため）。

- [ ] **Step 4: テストを走らせ、通ることを確かめる**

Run: `make check`
Expected: PASS。`grep -rn 'sigil-nvim' internal/ image/` がテストの「渡していない」の確かめ以外に何も出さない。

- [ ] **Step 5: コミット（確認してから）** `Neovim のデータと状態をプロジェクトごとのボリュームにする (#7 フェーズ 3)`

---

### Task 3b: dotfiles の実体を守る場所にし、purge に swap・undo の行を出す（セキュリティレビューを受けて追加）

設計書 23 章「ホストの Neovim の設定」「`sigil purge` の表示」と 5 章。

**Files:**
- Modify: `internal/project/project.go`（`CheckSafe`）
- Modify: `internal/app/purge.go`（一覧の表示）
- Test: `internal/project/project_test.go`、`internal/app/purge_test.go`

- [ ] **Step 1: 失敗するテスト**

```go
// TestCheckSafeFollowsSymlinksInsideSensitiveDirs: home/.config は実体のフォルダ、
//   home/.config/nvim -> home/src/dotfiles/nvim。
//   CheckSafe(home/src/dotfiles), CheckSafe(home/src), CheckSafe(home/src/dotfiles/nvim) → "秘密情報を含む場所" のエラー。
//   CheckSafe(home/src/app) → nil。
//   home/.config/broken -> home/nowhere（壊れたリンク）があっても、home/src/app は nil。
// TestPurgeWarnsNvimState: -nvim-state があれば stderr に "swap・undo"、-nvim-data だけなら出ない。
```

- [ ] **Step 2: `go test ./internal/project/ ./internal/app/ -run 'CheckSafe|PurgeWarnsNvimState'` → FAIL**
- [ ] **Step 3: 実装**: `CheckSafe` で、`sensitiveInHome` の各フォルダ（リンクを解決した実体）を `os.ReadDir` し、直下のシンボリックリンクを `filepath.EvalSymlinks` した先を守る場所に足す（エラーは飛ばす）。purge は `v == p.ContainerName+"-nvim-state"` の行の下に「Neovim の swap・undo（保存していない編集を含む）も消えます」。
- [ ] **Step 4: `make check` → PASS**
- [ ] **Step 5: コミット（確認してから）** `~/.config などの中のリンクの実体（dotfiles）をプロジェクトとして開けなくし、purge で swap・undo が消えることを知らせる (#7)`

---

### Task 4: 今の状態の記述と README を直す

**Files:**
- Modify: `image/Dockerfile:58-64`（lua / luarocks のコメントの「全プロジェクト共通のボリューム」「共通のボリューム」を「プロジェクトごとのボリューム」に。`ENV` は変えない）
- Modify: `CLAUDE.md`（「いま共通なのは `sigil-nvim-*` だけ」→ 共通のボリュームはない。全プロジェクトに見えるのは神託と `~/.config/nvim`、どちらも `:ro`）
- Modify: `README.md`（120・128・131 行目のあたりと、235-236 行目の `docker run` の例）

- [ ] **Step 1: Dockerfile のコメントと CLAUDE.md を直す**
- [ ] **Step 2: README を直す**

入れること:
- 「まだ全プロジェクトで共有しています」（120 行目）を消し、プロジェクトごとになったこと。
- 移行: 各プロジェクトで `sigil stop` してから入り直す。`sigil ls` と `docker ps -a --filter label=sigil.layout=4`（と `=3`、`=2`）で古いコンテナが残っていないことを確かめてから、`docker volume rm sigil-nvim-data sigil-nvim-state` で消してよい。中身は移さない（汚染も移るため）。
- プロジェクトごとに 1 回目の起動でプラグインと mason のダウンロードが走ること（Task 1 の目安の時間）と、ディスクの使用量。
- プラグインの更新はホストの Neovim で行い（`lazy-lock.json` はホストにある）、コンテナでは `:Lazy restore`（Task 1 の Step 4 の結果に合わせる）。
- `docker run` の例の 2 行を `<コンテナ名>-nvim-data` / `-nvim-state` に。

- [ ] **Step 3: 書き忘れを探す**

Run: `grep -rn 'sigil-nvim' --exclude-dir=.git . | grep -v 'docs/superpowers/plans/'`
Expected: 出るのは、移行の案内・決定事項・23 章の経緯・「渡していない」を確かめるテストだけ。

- [ ] **Step 4: コミット（確認してから）** `README・CLAUDE.md・Dockerfile のコメントを、Neovim のボリュームをプロジェクトごとにしたことに合わせる (#7)`

---

### Task 5: 実機で確かめる（14 章の手順）

一時フォルダにプロジェクト A・B を作り、`SIGIL_IMAGE=sigil:dev-test`、`PATH=/usr/local/bin:/usr/bin:/bin` で実行する。

- [ ] **Step 1: 分かれていること**

A で `./bin/sigil -- sh -c 'touch ~/.local/share/nvim/a ~/.local/state/nvim/a'`。B で `./bin/sigil -- ls -A ~/.local/share/nvim ~/.local/state/nvim`。
Expected: B に `a` がない。`docker inspect` で、A・B どちらにも `sigil-nvim-*` のマウントがなく、`sigil.layout=5`。

- [ ] **Step 2: ラベルと所有者**

`docker volume inspect <A のコンテナ名>-nvim-data` に `sigil.project=<A のパス>`。A の中で `stat -c '%U' ~/.local/share/nvim ~/.local/state/nvim` が `dev`。

- [ ] **Step 3: Neovim が動くこと（利用者に cmux のペインで）**

A で `sigil nvim .` → プラグインが入り、Go か TypeScript のファイルで LSP が動く。閉じてもう一度開くと、すぐ起動する。

- [ ] **Step 4: 古いコンテナ**

layout 4 のコンテナ（Task 3 の前の `bin/sigil` で作ったもの）が残っているプロジェクトで入ると、作り直しの案内が出る。

- [ ] **Step 5: stop と purge（purge は利用者に cmux のペインで）**

A で `sigil stop` → 案内が出る。`sigil purge` → 一覧に `-nvim-data`・`-nvim-state` があり、`y` で A のものだけが消える。B のもの、既存の `sigil-nvim-data`・`sigil-nvim-state`・`sigil:latest` は残る。

- [ ] **Step 6: 片付ける**

B を `sigil purge`（利用者に）、一時フォルダを消す。自分が作ったものだけが消えたことを `docker volume ls` と `docker ps -a` で確かめる。

---

### Task 6: レビューと PR

- [ ] **Step 1: ブランチ全体のコードレビュー**（`superpowers:requesting-code-review`）。指摘は対応するか、当てはまらない理由を書き残す。
- [ ] **Step 2: `/security-review`**。レビューのあとに足したコミットも、もう一度通す。
- [ ] **Step 3: PR を作る**（確認してから）。本文に issue #7 フェーズ 3、移行の手順、Task 1 の数字を書く。
- [ ] **Step 4: CI（`ci.yml`・`vulncheck.yml`）と `codecov/patch` が通ることを確かめる。**
- [ ] **Step 5: マージのあと、issue #7 にフェーズ 3 完了のコメント**（フェーズ 1・2 と同じ形。残り: フェーズ 4、神託のプラグインの LSP の確かめ）。
