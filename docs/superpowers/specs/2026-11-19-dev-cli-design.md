# sigil CLI 設計書

- 作成日: 2026-11-19
- 状態: 承認済み・実装済み
- 元になった文書: `docs/SPEC.md`（この設計書に統合し、削除済み）

この文書だけで `sigil` を実装・検証できるようにしている。仕様を変えるときはこの文書を更新し、末尾の「決定事項」に理由を残す。

---

## 1. 目的（なぜ作るか）

npm / PyPI などのサプライチェーン攻撃や、悪意あるリポジトリから、ホストの鍵を守る。

- プロジェクトのコードを動かすもの（Neovim の LSP、Claude Code、npm / cargo / go / composer / uv、テスト、開発サーバー）は**すべてコンテナの中**で動かす。
- 鍵（1Password、SSH、AWS）と `git commit` / `git push` は**ホストに残す**。
- コンテナには、そのプロジェクトのフォルダと、明示的に許可したものだけを渡す。

利用者の環境:
- macOS（Apple Silicon）、ターミナルは cmux、エディタは Neovim（LazyVim）。Claude Code をよく使う。
- 1 つのプロジェクトに対して cmux のペインを複数開き、`sigil nvim .`、`sigil claude`、`sigil`（開発サーバー用）をそれぞれ実行する。2 つ目以降は同じコンテナに入る。

もとはシェル版（`~/.local/share/devbox/bin/dev.sh`。コマンド名は `dev`）を使っていた。これを Go の単一バイナリで置き換え（v0.1.0）、その後、名前を `sigil` に改めた（決定事項を参照）。

### ゴール
- シェル版と同じ使い勝手で、テストで裏付けられた Go 版の `sigil`。
- 隔離の約束（下の「やってはいけないこと」）を、コードとテストの両方で守る。

### やらないこと
- 既存のコンテナとの互換。シェル版のコンテナは、Go 版の導入後に作り直す（古いものは layout ラベルで検出して `sigil stop` を促すだけ）。
- Linux や Windows のホスト対応。
- `op` を使う流れの実機検証（単体テストで担保する）。

### やってはいけないこと（技術的に動いても失敗とみなす）
- ホーム、`~/.ssh`、`~/.aws`、Docker ソケットをコンテナにマウントする。
- シークレットの値をコマンドライン引数、ログ、エラーメッセージに載せる。
- リポジトリに置かれた `.sigil` によって、確認なしにホストの環境変数がコンテナに渡る。
- 外部の Go モジュールに依存する（このバイナリはホストで動く、唯一の信頼された道具なので）。

## 2. 前提として用意されているもの

```
image/Dockerfile      ベースイメージ（Neovim / Claude Code / Node / Go / Rust / PHP / Python）
image/sigilcheck/    コンテナ内で隔離を点検する sigil-check の Go のソース（イメージのビルドでコンパイルされる。issue #23）
examples/             設定ファイルのひな形
```

（当初）`image/` の 2 ファイル（Dockerfile と bash の sigil-check）はまだ実際の docker でビルドしたことがない。検証の中で問題があれば直してよいが、変更点と理由は報告すること。

## 3. 技術的な制約

- **Go 1.27.5**（2026-12 時点の最新）。リポジトリ直下の `.tool-versions` に `golang 1.27.5` と書いて固定し、mise で入れる。`go.mod` は `go 1.27`。
- Go の標準ライブラリのみ。cgo なし（`CGO_ENABLED=0`）。macOS（arm64 / amd64）で動く 1 つのバイナリ。
- `image/` は `//go:embed` でバイナリに埋め込み、`sigil build` のときに一時フォルダへ書き出してビルドコンテキストにする。書き出すのは `Dockerfile` と、`sigilcheck/` の Go のソース（`_test.go` を除く）と、そのときに作る `sigilcheck/go.mod`（11 章の「sigil-check」）。
- ユーザー向けのメッセージとエラーは日本語。先頭に `sigil: ` を付けて標準エラーに出し、終了コード 1。
- コードのコメントは日本語で、「なぜそうしているか」を書く。

## 4. コマンド

| コマンド | 動作 |
|---|---|
| `sigil` | プロジェクトのコンテナに入る（なければ作る）。コマンドは `bash -l` |
| `sigil <command...>` | コンテナ内で `<command...>` を実行 |
| `sigil -- <command...>` | 下のサブコマンドと同名のコマンドを、コンテナ内で実行するため |
| `sigil stop` | このプロジェクトのコンテナを `docker rm -f`。プロジェクトごとのボリュームは残し、ネットワークは消す（21・26 章） |
| `sigil purge` | このプロジェクトのコンテナと、プロジェクトごとのボリュームとネットワークを、確認のうえ消す（21・26 章） |
| `sigil ls` | sigil のコンテナ一覧（`docker ps -a --filter label=sigil.project`、名前・状態・プロジェクトのパスを表で） |
| `sigil check` | コンテナ内で `sigil-check` を実行 |
| `sigil build [args...]` | イメージをビルド。追加の引数は `docker build` に渡す |
| `sigil commit [-- <path>...]` | コンテナで用意したコミットメッセージで、確認のうえホストの git でコミットし、push するかを別に確かめる（17 章） |
| `sigil help` / `-h` / `--help` | 使い方を表示 |
| `sigil --version` / `-V` | 版を 1 行で標準出力に表示（`sigil v0.4.0 (commit 57a801c, go1.27.4, darwin/arm64)`） |

- `build`、`ls`、`help`、`--version` はプロジェクトの外でも動く。それ以外はプロジェクトを特定してから動く。
- `help` と `--version` は docker も `op` も使わない（op run への置き換えより前に答える）。
- `--version` の版は、`make build` が `-ldflags "-X github.com/FrontWorksDev/sigil/internal/app.version=$(git describe --tags --always)"` で埋め込む。英数字と `._+-` 以外を含むときは埋め込まない。埋め込まれていなければ、`runtime/debug.ReadBuildInfo()` の `Main.Version`（`go install ...@v0.6.0` ならタグ名）を使う。これも `(devel)`・空・英数字と `._+-` 以外を含むときは `dev`。コミットは `runtime/debug.ReadBuildInfo()` の `vcs.revision`（先頭 7 文字）と `vcs.modified`（真なら `-dirty`）から取り、なければ省く。
- `--version` / `-V` の後ろに引数があれば、エラーにする（終了コード 1）。
- `commit` はホストで動くコマンドで、コンテナの中では実行しない。docker は、コンテナでフックを実行するときだけ使う。
- `sigil stop` で対象のコンテナがないときは「<名前> はありません」と出して終了コード 0（シェル版と同じ）。
- `sigil ls` の書式: `--format 'table {{.Names}}\t{{.Status}}\t{{.Label "sigil.project"}}'`。

環境変数:
- `SIGIL_IMAGE`: イメージ名（既定 `sigil:latest`）
- `SIGIL_CONTEXT`: 設定されていれば、埋め込みの代わりにこのフォルダを `sigil build` のビルドコンテキストにする

## 5. プロジェクトの特定

1. カレントディレクトリ（シンボリックリンク解決済み）から上へ `.git`（フォルダでもファイルでもよい）を探し、最初に見つかった場所をリポジトリの最上位にする。`.git` の中で実行したときは、その親。見つからなければ、カレントディレクトリそのもの。結果もシンボリックリンクを解決する。git は呼ばず、`.git` の中身（`core.worktree`、`gitdir:`）も読まない。`.git` はリンクをたどらずに（`os.Lstat`）確かめ、最初に見つけた `.git` が、シンボリックリンク、フォルダでも普通のファイルでもないもの、自分のものでないもの、ハードリンクが複数あるファイルのどれかなら、それより上は見ずにカレントディレクトリにする。`.git` を置いたフォルダが自分のものでないときも同じ。そのときは、使わなかった `.git` と理由を注意として出す（24 章）。
2. **次の場所は拒否する**（エラーで終了し、docker を一切呼ばない）:
   - `/`、`/Users`、`/home`、ホームディレクトリそのもの
   - ホームディレクトリを含むフォルダ（ホームがその配下にある）
   - 秘密情報を含む場所（`~/.ssh`、`~/.aws`、`~/.gnupg`、`~/.docker`、`~/.config`、`~/Library`、`$XDG_CONFIG_HOME/sigil`、`$XDG_STATE_HOME/sigil`）の中、またはそれを含むフォルダ。守る場所そのものがシンボリックリンクなら、その実体（数珠つなぎなら途中のリンクの場所も）を守る。ホームの下の守る場所（`~/.ssh` から `~/Library` まで）の**中にあるシンボリックリンクの実体と途中のリンクの場所**も守る。`~/.config` は深さ 4 まで、ほかは直下だけを見る（`~/.config/nvim -> ~/src/dotfiles/nvim` や、stow でファイルごとにリンクした dotfiles。23 章）
   - git リポジトリではないフォルダで、直下に `.git` を持つフォルダがあるもの（その `.git` が書き込める状態でマウントされるため）。git リポジトリの中（モノレポなど）なら対象外
3. 比較は文字列ではなく、ファイルの同一性（`os.SameFile`）で行う。macOS の APFS は大文字小文字を区別しないので、`/users/<name>` も `/Users/<name>` と同じ場所として扱う。存在しないパスは、大文字小文字を無視した文字列で比べる。

### コンテナ名

シェル版と同じ規則にする。

```
sigil-<safe>-<key>
  safe: フォルダ名の各バイトのうち [A-Za-z0-9_.-] 以外を "-" に置き換え、先頭 40 バイトに切り詰めたもの
  key:  プロジェクトのフルパス（末尾改行なし）の SHA-256 の 16 進表記の先頭 8 文字
```

テストベクトル:

| プロジェクトのパス | コンテナ名 |
|---|---|
| `/tmp/t/home/proj` | `sigil-proj-33bf5961` |
| `/tmp/t/home/my proj` | `sigil-my-proj-42cb34c6` |

### コンテナ内のパス

`/workspace/<フォルダ名>`。
- WakaTime などはフォルダ名からプロジェクト名を判定するので、フォルダ名はそのまま使う（スペースや日本語もそのまま）。
- ただし `:` か `,` を含む場合は docker の `-v` と衝突するので、上の `safe` を使う。
- ホスト側のパス（親フォルダを含む）に `:` があると、`-v` で正しくマウントできないので、フォルダ名を変えるよう求めるエラーで終了する（決定事項を参照）。

カレントディレクトリがプロジェクトのサブフォルダなら、コンテナ内でも対応するサブフォルダで実行する（例: ホストの `<root>/web/src` → `/workspace/<name>/web/src`）。

プロジェクトの外や、名前が前方一致するだけの別フォルダ（`/src/app` に対する `/src/application`）では、プロジェクトの最上位にする。

## 6. 設定ファイル

| ファイル | 内容 | 確認 |
|---|---|---|
| `<project>/.sigil` | このプロジェクトに渡す環境変数名とポート | 内容が変わるたびに確認する |
| `<project>/.env` | 値（1Password の `op://` 参照、キーチェーンの `keychain://` 参照） | — |
| `$XDG_CONFIG_HOME/sigil/config`（既定 `~/.config/sigil/config`） | 全プロジェクト共通の環境変数名とポート、読む専用キーチェーン（19 章）、`ro` でマウントしてよい範囲（20 章） | 不要（ホストのファイル） |
| `$XDG_CONFIG_HOME/sigil/secrets.env` | 全プロジェクト共通の値（`op://` / `keychain://` の参照だけ。生の値はエラー、19 章） | — |

`XDG_CONFIG_HOME` と `XDG_STATE_HOME` は、絶対パスのときだけ使う。空や相対パスなら無視して既定（`~/.config`、`~/.local/state`）を使う（XDG Base Directory の仕様と同じ）。相対パスはカレントディレクトリ（プロジェクトの中）が基準になり、全体設定・承認記録・Claude Code の共通の設定（22 章）を、コンテナが書き込めるプロジェクトの中から読んでしまうため。

`sigil` は `.env` と `secrets.env` を中身まで解析しない。`op://` を含むかどうかを調べるだけで、値は表示しない。

### `.sigil` / `sigil` の書式

```
# コメント（# 以降は無視）
env DATABASE_URL        # ホストの環境変数を同じ名前で渡す。値は書かない
port 5173               # 127.0.0.1:5173 -> コンテナ 5173
port 8080:80            # 127.0.0.1:8080 -> コンテナ 80
ro ~/src/some-library   # /workspace/some-library に読み取り専用でマウント（20 章。.sigil でだけ書ける）
```

- **シェルとして実行しない**。1 行ずつ、空白で区切って読むだけ。
- 1 行はちょうど 2 語。違えばエラー。空行とコメントだけの行は読み飛ばす。
- `env` の名前は `^[A-Za-z_][A-Za-z0-9_]*$`。次は拒否する: `SSH_AUTH_SOCK`、`PATH`、`HOME`、および `DOCKER_`、`XDG_`、`SIGIL_`、`GIT_`、`OP_`、`LD_`、`DYLD_` で始まる名前。
- プロジェクトの `.sigil` と `.env` は、シンボリックリンクを拒否する（`~/.netrc` などへのリンクで、ホストの秘密を読ませないため）。全体設定は dotfiles の管理でリンクにされることがあるので許す。どのファイルも、通常のファイル以外（FIFO、デバイス）と 64KiB を超えるものは拒否する。
- `port` は `^[0-9]{1,5}(:[0-9]{1,5})?$`。
- `keychain <パス>` は全体設定でだけ書ける（19 章）。プロジェクトの `.sigil` に書けばエラー。
- `ro <パス>` はプロジェクトの `.sigil` でだけ書ける（20 章）。全体設定に書けばエラー。
- `ro_root <パス>` は全体設定でだけ書ける（20 章）。`.sigil` に書けばエラー。
- `.sigil` に NUL があればエラー（承認のハッシュの区切りに使うため。20 章）。
- `env` / `port` / `keychain` / `ro` / `ro_root` 以外はエラー。
- エラーメッセージは `<ファイル>:<行番号>: <内容>` の形。ファイルはフルパスで示す。
- プロジェクトの設定と全体の設定は合わせて使う。環境変数名の重複は 1 つにまとめる（最初に出たものの順を保つ）。
- 列挙された変数がホストで設定されていなければ、注意を出して渡さない。

### `.sigil` の承認

リポジトリに勝手に置かれた `.sigil` で、ホストの環境変数が黙って渡らないようにするための仕組み。

- 対象: プロジェクトの `.sigil` と、`.env` のうち 1Password から読み込む「名前と参照の組」（7 章で選んだもの）。組を対象にするのは、承認した名前が、どの 1Password 項目から値を取るかを後から差し替えられないようにするため。`.env` の生の内容ではないので、アプリの設定の行を変えても確認し直さない。
- 記録場所: `$XDG_STATE_HOME/sigil/approved/<key>`（既定 `~/.local/state/sigil/approved/<key>`）。`<key>` はコンテナ名の key と同じ。
- 中身: `"sigil\0" + .sigil + "\0env\0" + <組から作った env ファイル>` の SHA-256 の 16 進表記（64 文字）と改行。組がなければ env ファイルの部分は空。比べるときは前後の空白と改行を無視する。
- コンテナを**新しく作るとき**に、`.sigil` か組があって記録と一致しなければ確認する:
  - 渡す環境変数名とポートの一覧（`.sigil` の分）を表示する。全体設定は別に渡される旨も表示する。
  - 組の名前ごとに、1Password の参照先（`op://vault/item/field`）を表示する。
  - 入力は `/dev/tty` から読む（標準入力ではない）。開けなければエラーで終了する。
  - `y` / `Y` / `yes` / `YES` 以外は中止。中止したら docker を呼ばない。
  - 承認したら記録を書く（フォルダ 0700、ファイル 0600）。
- 全体設定は確認しない。
- `op run` から起動し直された側（`SIGIL_INNER`）でも、記録との照合は行う（確認はしない）。一致しなければエラー。`SIGIL_INNER` を外から設定されても、承認を回避できないようにするため。

## 7. 1Password（op run）

`op run --env-file` は、`op://` の参照だけでなく、ファイル中のすべての `KEY=VALUE` を、起動し直した sigil 自身の環境変数にする。プロジェクトの `.env` をそのまま渡すと、次の問題がある。
- `.env` に `DOCKER_HOST` や `PATH` を書かれると、sigil が攻撃者の docker に秘密を送ったり、偽の docker を実行したりしてしまう。
- sigil が確かめたあとで `.env` を差し替えられると、確かめていない内容が使われる。
- sigil と op run で `.env` の解釈（改行、引用符など）がずれると、別の名前が設定されうる。

そこで、プロジェクトの `.env` からは、次をすべて満たす行だけを「1Password から読み込む名前と参照の組」として選ぶ（値は参照のときだけ読み、それ以外は保持しない）:
- 値が `op://` 参照である。参照ではない行（`VITE_API_URL` などのアプリの設定）は、アプリがコンテナ内で `.env` を直接読むので、sigil は扱わない。
- 名前が設定（`.sigil` / 全体設定）で列挙されている。列挙されていなければ、注意を出して使わない。
- 名前が 6 章の拒否する名前ではない。拒否する名前なら、注意を出して使わない。

参照に表示されない文字（ESC などの制御文字、U+202E などの書式文字、幅のない文字。`unicode.IsPrint` が偽のもの）・引用符・バックスラッシュ・`$`・バッククォートがあれば、行番号付きのエラーで終了する（確認の画面を偽装させない／op run の解釈を変えさせないため）。日本語と、半角・全角の空白は使える。

選んだ組だけで env ファイル（`NAME="op://..."` の行）を作り直し、本人だけが読める一時フォルダ（`$TMPDIR/sigil-op-*`、0700。ファイルは 0600）に置いて、それを op run に渡す。一時フォルダの場所は環境変数 `SIGIL_OP_TMP` で起動し直した側に伝え、そちらで消す（`$TMPDIR/sigil-op-*` の形のときだけ）。

全体の `secrets.env` はホストのファイルなのでそのまま渡すが、6 章の拒否する名前があればエラーにする。参照ではない値（生の値）の行もエラーにする（19 章「全体の secrets.env の生の値」、issue #27）。

`op://` を読み込むものがあるのに `op` が PATH にないときは、その旨を注意として出して続行する。

コンテナを**新しく作るとき**、`op` が PATH にあり、選んだ組があるか、全体の `secrets.env` に `op://` があれば、`op run` 経由で自分自身を起動し直す。

```
op run --no-masking --env-file=$TMPDIR/sigil-op-*/env --env-file=<config>/secrets.env -- <自分の実行ファイルの絶対パス> <元の引数...>
```

- `--env-file` は、読み込むものがあるファイルだけを、**プロジェクト → 全体の順**で付ける。後のファイルが優先されるので、プロジェクトの `.env` で全体のシークレットを上書きされないようにするため。
- `--no-masking` は必須。付けないと出力が加工され、Neovim などの対話的なプログラムが壊れる。
- 環境変数 `SIGIL_INNER=1` を付けて起動する。起動し直した側では、承認の確認と `op run` をしない（無限ループ防止）。
- `syscall.Exec` でプロセスを置き換える。**置き換えたあとの処理は続けない**ことをコードで明示する（テストで Exec を偽物にしたとき、そのままコンテナ作成に進まないように）。
- 確認（6 章）は `op run` より前に行う。1Password のロックを解除する前に、何を渡すかを見せるため。

## 8. コンテナの作成

- イメージ（`docker image inspect`）がなければ、「`sigil build` を実行してください」というエラーで終了する。
- `.git` がなければ、「ホスト側で git init / clone してください」と注意を出して続行する。

`docker run` の引数（順序は問わないが、最後の直前に `-w`、最後にイメージ名）:

```
run -d --init
--name <コンテナ名>
--hostname sigil
--network <コンテナ名>-net                             # プロジェクトごと（26 章）
--label sigil.project=<プロジェクトのホスト側パス>
--label sigil.layout=6
--label sigil.ro=<承認した ro の JSON。なければ []>      # 20 章
--label sigil.claude=<神託の解決したパス。なければ空>  # 22 章
--label sigil.git=<.git を読み取り専用でマウントしたら 1、なければ 0>  # 25 章
--cap-drop=ALL
--security-opt=no-new-privileges
-v <project>:<コンテナ内パス>
-v <project>/.git:<コンテナ内パス>/.git:ro          # .git が本物のフォルダか普通のファイルの場合のみ（シンボリックリンクはマウントしない。24 章）
-v <home>/.config/nvim:/home/dev/.config/nvim:ro    # ホストにある場合のみ
-v <神託の解決したパス>:/etc/claude-code:ro          # ~/.config/sigil/claude がある場合のみ（22 章）
-v <ro のホスト側パス>:/workspace/<名前>:ro          # .sigil の ro ごと（20 章）
-e SIGIL_PROJECT_DIR=<コンテナ内パス>
-e GIT_CONFIG_COUNT=1
-e GIT_CONFIG_KEY_0=safe.directory
-e GIT_CONFIG_VALUE_0=<コンテナ内パス>
-v <コンテナ名>-cache:/home/dev/.cache      # プロジェクトごと（21 章）
-v <コンテナ名>-go:/home/dev/go
-v <コンテナ名>-cargo:/home/dev/.cargo
-v <コンテナ名>-claude:/home/dev/.claude    # 22 章
-v <コンテナ名>-nvim-data:/home/dev/.local/share/nvim    # 23 章
-v <コンテナ名>-nvim-state:/home/dev/.local/state/nvim
--tmpfs /home/dev/.cache/gh:rw,noexec,nosuid,nodev
-e <NAME>                          # 設定で渡す環境変数ごと。値は付けない
-p 127.0.0.1:<host>:<container>    # ポートごと。必ず 127.0.0.1
-w <コンテナ内パス>
<イメージ名>
```

理由（コードのコメントに残すこと）:
- `.git` を読み取り専用にするのは、ホストの git が実行する hooks や config を、コンテナから書き換えさせないため。
- Neovim の設定を読み取り専用にするのは、ホストの Neovim も同じファイルを読むため。
- ホーム、`~/.ssh`、`~/.aws`、Docker ソケットは**絶対にマウントしない**。
- `-e NAME` に値を付けないのは、docker が `sigil` のプロセスの環境から値を読むので、値がコマンドライン（`ps` で見える）に載らないため。
- `~/.cache/gh` に tmpfs を重ねるのは、gh のキャッシュ（`gh run view --log` の Actions のログなど）が非公開のリポジトリのデータで、共有の `sigil-cache` に置くとほかのプロジェクトのコードから読めるため（issue #12）。`~/.cache` をプロジェクトごとにした（21 章）あとも残す。CI に出た秘密を含みうるログを、ディスクに残さないため。
- `~/.cache`・`~/go`・`~/.cargo` をプロジェクトごとにするのは、キャッシュの中身が読むときに検証されず、共有するとほかのプロジェクトのコンテナでコードを実行できるため（21 章）。
- `docker run` の前に、プロジェクトごとのボリュームを `docker volume create` で作り、ラベルを確かめる（21 章）。
- プロジェクトごとのネットワークに入れるのは、既定の bridge ではコンテナ同士の通信が許され、ほかのプロジェクトのコンテナで待ち受けているものに接続できるため。`docker run` の前に `docker network create` で作り、ラベルを確かめる（26 章）。

`docker run` の標準出力（コンテナ ID）は捨て、標準エラーは表示する。

### WakaTime

作成後、コンテナに `WAKATIME_API_KEY` が渡っていれば、コンテナ内に `~/.wakatime.cfg` を作る。キーはコンテナ内の環境変数から読み、ホストのコマンドラインには載せない。

```
docker exec <name> sh -c '[ -n "${WAKATIME_API_KEY:-}" ]'                 # 成功したら次へ
docker exec <name> sh -c 'umask 077; printf "[settings]\napi_key = %s\n" "$WAKATIME_API_KEY" > "$HOME/.wakatime.cfg"'
```

## 9. 既存のコンテナ

- **状態の判定は終了コードで行う**。`docker container inspect` は、コンテナが存在しないときも、docker が使えないときも、**空行を出力して**失敗する。出力で判定すると存在すると誤判定し（シェル版で実際に起きた不具合）、失敗をすべて「ない」とすると Docker Desktop が止まっているときに誤った案内になる。
  - そこで `docker ps -a --filter name=<name> --format '{{.Names}}\t{{.State}}\t{{.Label "sigil.layout"}}'` を使う。名前が完全に一致する行がなければ「ない」。コマンドが失敗したら、「docker に接続できません。Docker Desktop が起動しているか確認してください」で終了する（`sigil stop` も同じ）。回帰テストを書くこと。
- ラベル `sigil.layout` が `6` でなければ、「このコンテナは古い sigil で作られています。sigil stop してから、もう一度実行してください」で終了する。
- つながっているネットワーク（`docker ps` の `{{.Networks}}`）が `<コンテナ名>-net` だけでなければ、作り直しを案内して終了する（26 章）。
- 停止していれば `docker start`。
- 既存のコンテナに入るときは、設定の読み込み・承認・`op run` を行わない（作成時に渡したものが使われる）。

## 10. コンテナ内での実行

```
docker exec <-it または -i> -e TERM=xterm-256color -e COLORTERM=truecolor -w <作業フォルダ> <name> <command...>
```

- 標準入力と標準出力がどちらも端末なら `-it`、そうでなければ `-i`。
- `sigil check` で、ホストが色を止めているときだけ `-e NO_COLOR=1` を足す（16 章）。
- `TERM` を固定するのは、cmux（Ghostty 系）の独自の端末情報がコンテナ内にないため。
- `syscall.Exec` で docker に置き換える（Neovim や Claude Code に端末をそのまま渡すため）。docker は `exec.LookPath` で絶対パスにしてから渡す。

## 11. sigil build

```
docker build --pull --build-arg USER_UID=<os.Getuid()> --build-arg USER_GID=<os.Getgid()> --build-arg SIGIL_REFRESH=<ビルドした時刻> -t <image> [追加の引数...] <ビルドコンテキスト>
```

ツールを毎回最新版に取り直すため、docker のキャッシュを次のように扱う（issue #16。決定事項を参照）。

- `--pull`: 手元にある土台のイメージ（`node:lts-trixie-slim`、`php:cli-trixie`、`ghcr.io/astral-sh/uv:latest` など）も取り直す。
- `SIGIL_REFRESH`: 毎回違う値（ビルドした時刻、UTC の RFC 3339）を渡す。Dockerfile では PHP 拡張・言語ランタイムのコピー・ユーザーの作成の後ろ、ツールを取ってくる手順（Neovim の `stable`、pnpm・yarn・tree-sitter CLI、`uv python install`、Bun のコピー、wakatime-cli・lazygit・gh の `latest`、Claude Code の `install.sh`）の前で `ARG SIGIL_REFRESH` を宣言する。ARG は後ろの `RUN` に環境変数として渡るので、そこから後ろの `RUN` は毎回作り直される。
- apt で入れるもの（基本ツール、LazyVim が使うツール、Playwright の依存関係の 3 つの `apt-get install`）、PHP 拡張、言語ランタイムの `COPY --from`、ユーザーの作成（rustup の `chown -R` を含む）は、`ARG SIGIL_REFRESH` より前に置いてキャッシュのままにする。どれも土台のイメージと UID / GID だけで決まり、土台が更新されれば `--pull` で取り直したときに作り直される。すべて作り直すときは `sigil build --no-cache`。
- `ARG SIGIL_REFRESH` は `ENV` ではないのでコンテナの環境変数には残らないが、BuildKit は `RUN` が使った ARG をイメージの履歴（`docker history --no-trunc`）に残す。ARG で秘密を渡さない。
- 毎回イメージの ID が変わるので、前の `sigil:latest` は名前のないイメージ（`<none>`）として残る。sigil は消さない（利用者の Docker 資源を消さない方針のため）。README で `docker image prune` を案内する。
- 手元にしかない土台のイメージを使うときやオフラインのときは、`--pull` で失敗する。README で `--pull=false` を案内する。
- `SIGIL_CONTEXT` で別の Dockerfile を使うときは、その Dockerfile にも `ARG SIGIL_REFRESH` がなければ毎回の取り直しは効かない（docker は「使われなかったビルド引数」の警告を出す）。
- 追加の引数は sigil が付ける引数より後ろに置く。docker は同じ指定が重なると後ろのものを使うので、`--pull=false` などで上書きできる。
- `ARG SIGIL_REFRESH` の位置は、`image/embed_test.go` で確かめる（ツールを取ってくる手順が前に来たら失敗する）。

標準出力・標準エラーとも表示する（演出するときは 16 章のとおり）。終わったら一時フォルダを消す（`SIGIL_CONTEXT` を使ったときは何も消さない）。

### イメージに入れるもの

ツールは基本的にビルドの時点の最新版（決定事項を参照）。

- Neovim（公式リリース）、Claude Code（公式のネイティブインストーラー）、Node.js（最新の LTS）、Go、Rust、PHP（公式 `php:cli-trixie` が土台）、Composer、tree-sitter CLI
- **Neovim の展開**（issue #35）: 公式リリースの tar.gz を root で `/opt` に展開するときは、`tar --no-same-owner --no-same-permissions` にする。アーカイブに記録された所有者（公式は 1001:1001）と権限を使わず、root の所有で、グループとほかのユーザーが書き込めない状態にする（`dev` から書き換えられないように）。
- **pnpm / yarn**（issue #38）: Node 26 から corepack が同梱されなくなったので、ビルドのときに root で `npm install -g pnpm yarn` で入れる（`/usr/local/lib/node_modules`。root 所有でコンテナの中から書き換えられない）。入らなければビルドを失敗させる。yarn は 1 系で、Yarn 2 以降のプロジェクトは `.yarn/releases` に本体を持っていれば yarnPath で動く（持っていなければ、Yarn 1 が「Corepack を有効にして」と言って止まる）。pnpm は `packageManager` の版を自分でダウンロードして切り替え、その本体を `~/.local/share/pnpm`（コンテナごと）に置く。ストアは `ENV pnpm_config_store_dir=~/.cache/pnpm/store` にする（pnpm 12 用）。`packageManager` で切り替わった pnpm 9・10 はこれを読まないので、イメージの `~/.config/pnpm/rc` にも `store-dir` を書く。メタデータのキャッシュ（`~/.cache/pnpm`）・ストア・yarn のキャッシュ（`~/.cache/yarn`）はプロジェクトごとのボリューム（21 章）に入る。
- **Bun**（issue #47）: 公式イメージ `oven/bun:debian`（glibc。`latest` と同じイメージ）から `/usr/local/bin/bun` をコピーし、`bunx` はそのリンク。uv と同じく `ARG SIGIL_REFRESH` の後ろに置く。`bun install` のキャッシュ、`bun add -g` で入れたもの、`bunx` が取ってきたパッケージは、すべて `~/.bun`（ボリュームではなくコンテナごと）に置かれる。`~/.bun/bin` は PATH に足さない。公式の `install.sh` は dev ユーザーが書き込める `~/.bun` に本体を置くので使わない。
- **Python**: uv で最新の安定版を `/opt/uv-python` に入れ、`/usr/local/bin/python3`（と `python`）から指す。pip は同梱されているが、EXTERNALLY-MANAGED の印があるので venv の外では使えない（`pip install --user` も拒否される）。パッケージは venv（`uv venv` / `python3 -m venv`）か `uvx` で入れる。root の `~/.local/bin` にリンクを作らないよう `--no-bin` を付ける。
- Python のマイナー版は、イメージを作り直したときの最新に変わる。そのとき、前の版で作った venv（`python3 -m venv` は `/usr/local/bin/python3` を、`uv venv` は `/opt/uv-python/cpython-3.x-…` を指す）は動かなくなるので、作り直す（`uv sync` などは自動で作り直す）。
- **uv / uvx**: 公式イメージ `ghcr.io/astral-sh/uv` からコピーする。MCP サーバーの多くは `uvx <package>` で起動する。`uvx` のキャッシュは `~/.cache/uv`（プロジェクトごとのボリューム `<コンテナ名>-cache` で永続化）。以前は全プロジェクトで共有していて、あるプロジェクトのコードがキャッシュの中の環境を書き換えると、ほかのプロジェクトの `uvx` で実行されてしまったので、プロジェクトごとにした（21 章）。
- **wakatime-cli**: GitHub のリリースから取り、同じリリースの `checksums_sha256.txt` で照合して `/usr/local/bin/wakatime-cli` に置く。vim-wakatime は PATH の `wakatime-cli` を使い、Python による自動ダウンロードをしなくなる。
- `~/.local` と `~/.wakatime` は永続化しない（`uv tool install` で入れたものや、プロジェクトの指定で uv がダウンロードした別の版の Python（`~/.local/share/uv/python`）は、コンテナを作り直すと消え、次に使うときにまたダウンロードされる）。Claude Code の本体はイメージの `~/.local/bin/claude` にあるので、永続化するとイメージの更新が反映されなくなる。
- Neovim の Python プロバイダ（pynvim）は入れない。
- **LazyVim が使うツール**（issue #11）: apt から `lua5.1` / `liblua5.1-0-dev` / `luarocks`（lazy.nvim の rocks）、`libsqlite3-dev`（snacks.picker の履歴。FFI で `libsqlite3.so` を読む）、`bat`（`batcat` に `bat` のリンクを張る）、`git-delta`。lazygit は GitHub のリリースから最新を取り、同じリリースの `checksums.txt` で照合する。
- **差分の表示**: `/etc/gitconfig` に `core.pager = delta --navigate`、`interactive.diffFilter = delta --color-only` を書く（navigate を `[delta]` の節に書くと lazygit から呼ばれた delta にも効き、lazygit の中では動かずに見出しの印だけが出るため、git のページャーの引数にする）。lazygit の設定は `/etc/xdg/lazygit/config.yml`（`git.diffRenderers` に `delta --{{colorScheme}} --paging=never`）。どちらも root 所有。
- **Playwright の依存関係**（issue #50）: Chromium が起動するのに要る共有ライブラリ（Playwright が不足として示した 16 個と、本体の Chromium に要る 4 個。trixie の t64 の名前）と、フォント（`fonts-liberation`・`fonts-ipafont-gothic`・`fonts-noto-color-emoji`）を apt で入れる。`npx playwright install-deps` は root で npm のコードを動かすことになるので使わない。ブラウザの本体はイメージに入れず、各プロジェクトで `npx playwright install chromium` する（`~/.cache/ms-playwright`、プロジェクトごとのボリューム）。Firefox / WebKit の依存関係は入れない。
- 画像の表示（snacks.image、`magick` / `chafa` など）、ゴミ箱（`trash-cli`）、`xdg-open`、Ruby / Perl / Node の Neovim プロバイダは入れない。プロバイダの警告を消す設定は `examples/nvim-sigil.lua` に載せる。
- **gh**（issue #12）: GitHub のリリースから最新を取り、同じリリースの `gh_<版>_checksums.txt` で照合して `/usr/local/bin/gh` に置く。新しい版の知らせは `GH_NO_UPDATE_NOTIFIER=1` で止める（更新はイメージの作り直しで行う）。トークンはイメージにも全体設定にも入れず、プロジェクトの `.sigil` / `.env` で `GH_TOKEN` として渡す（手順は README）。`gh` の設定（`~/.config/gh`）と拡張機能（`~/.local/share/gh`）は共有ボリュームに置かれないので、プロジェクトをまたいで alias や拡張機能が動くことはない。キャッシュ（`~/.cache/gh`）は共有の `sigil-cache` の中になるので、コンテナごとの tmpfs を重ねる（8 章）。
- `sigil-check` の「ツール」の一覧に、`pnpm` / `yarn` / `bun` / `python3` / `uv` / `gh` / `wakatime-cli` / `lua5.1` / `luarocks` / `lazygit` / `bat` / `delta` を含める。
- **`sigil-check` の GitHub のトークンの点検**（issue #12）: `GH_TOKEN` か `GITHUB_TOKEN` があるときだけ、「外界の鍵 ── GitHub のトークン」の欄を出す。値は表示しない。
  - 種類を先頭の文字列で判定する。`github_pat_`（fine-grained PAT）は ✓、`ghp_`（classic PAT）と `gho_`（OAuth のトークン）はリポジトリを絞れないので ✗、それ以外は注意。
  - 期限は、`https://api.github.com/rate_limit`（回数の制限に数えられない）の応答ヘッダー `github-authentication-token-expiration` から読み、あと何日かを出す。8〜90 日なら ✓、期限がない・90 日を超える・7 日以内なら注意、切れていれば ✗。401 なら ✗。問い合わせられないときは注意にとどめる。問い合わせは sigil-check が Go の `net/http` で直接行う（issue #23 で `gh api` から変えた。下の「sigil-check」）。
  - 注意（`!`）は失敗に数えず、最後の 1 行に件数を添える。
  - 権限そのもの（Contents の書き込みなど）は確かめない（決定事項を参照）。

### sigil-check（issue #23）

コンテナの中で隔離を点検するプログラム。以前は bash のスクリプトだったが、判定が増えてテストできないまま壊れやすくなったので、Go で書き直した。点検の項目・表示・終了コードは bash 版を引き継ぎ、設計段階のセキュリティレビューを受けて次の点だけを変える（決定事項を参照）。

- **絶対パスで実行する**: `sigil check` は `docker exec … /usr/local/bin/sigil-check` を実行する。`ENV PATH` では `~/go/bin`・`~/.cargo/bin` が `/usr/local/bin` より前にあり、名前だけで実行すると、そこに置かれた偽の `sigil-check` が、このプロジェクトの環境変数（トークンなど）付きで動き、偽の「結界は完全です」を出せたため。決めた当時は共有ボリュームで、別のプロジェクトが置けた。21〜23 章で共有のボリュームをなくしたあとも、同じプロジェクトのコードは置けるので、絶対パスのままにする。
- **分からないときは ✗（fail-closed）**:
  - 秘密情報: `os.Lstat` で調べ、「見えない」とするのは無いと分かったとき（`ENOENT` / `ENOTDIR`）だけ。リンク先のないシンボリックリンクは「見えている」、権限のエラーなどは「確かめられない」として ✗。
  - 書き込みの試し: `os.CreateTemp` で毎回違う名前のファイルを作る（決まった名前だと、同じ名前のものが先にあるだけで失敗し、書き込めるのに ✓ になる）。読み取り専用とみなすのは `EROFS`（読み取り専用のマウント）のときだけで、作れたら ✗、ほかのエラー（`EACCES` / `EPERM` を含む）は「確かめられない」として ✗。sigil は `.git` も Neovim の設定も `:ro` でマウントするので、本来のエラーは必ず `EROFS` になる。`EACCES` を数えると、プロジェクトのコードが自分で作った `.git` を `chmod 555` にしただけで ✓ になるが、持ち主は chmod し直して書き換えられる。`.git` が普通のファイル（git worktree / submodule の `gitdir:` のファイル）なら、作らず切り詰めずに書き込み用に開けるかを試す（`O_WRONLY|O_NONBLOCK|O_NOFOLLOW`。書き換えられると、ホストの git を偽の hooks のある gitdir に向けられるため）。フォルダでもファイルでもなければ（シンボリックリンク、FIFO など）「点検できない」として ✗。
  - `/proc/self/status`: `CapEff` は 16 進数として読んで 0 なら ✓。`CapEff` / `NoNewPrivs` の行がない・読めないときは「確かめられない」として ✗。
  - `hosts.yml`: 読めないとき（無いときを除く）は「確かめられない」として ✗。`GH_CONFIG_DIR` があれば、その中の `hosts.yml` も見る（`filepath.Clean` で既定の場所と同じなら 1 回だけ）。ファイルは `O_NONBLOCK` で開き、普通のファイルだけを読む（FIFO に差し替えられて点検が止まらないように）。
- **トークンの期限は `net/http` で直接問い合わせる**（`gh` を使わない）。PATH の偽の `gh`、`gh` の設定や環境変数（`GH_HOST`、`GH_DEBUG` など）に左右されないため。「gh が見つからない」の注意はなくなる。

- **置き場所**: `image/sigilcheck/`（`package main`）。Go の標準ライブラリだけを使い、cgo を使わない。sigil 本体のパッケージ（`internal/`）は import しない（ビルドコンテキストにモジュールごと持ち込むことになるため）。標準ライブラリしか import していないことはテストで確かめる。sigil 本体からも import しない。
- **ホストで動くものは増えない**: ホストの sigil は、`sigil build` でソースをビルドコンテキストに書き出すだけ。`sigil check` は今までどおり `docker exec … sigil-check` の出力をそのまま流す（整形はコンテナの側。16 章）。
- **ビルド**: Dockerfile の多段ビルドでコンパイルする。土台は既にある `go` ステージ（`golang:trixie`。`--pull` で毎回最新）。

  ```dockerfile
  FROM go AS sigil-check-build
  WORKDIR /src
  COPY sigilcheck/ ./
  RUN CGO_ENABLED=0 GOTOOLCHAIN=local GOPROXY=off go build -trimpath -buildvcs=false -o /out/sigil-check .
  ...
  COPY --chmod=755 --from=sigil-check-build /out/sigil-check /usr/local/bin/sigil-check
  ```

  - `GOTOOLCHAIN=local` と `GOPROXY=off` で、ビルドの途中に別の toolchain やモジュールを取りに行かせない。
  - `--platform` は付けない。docker の既定の arch（arm64 / amd64）でコンパイルされ、最後のイメージと同じになる。
  - ビルドのステージには `ARG SIGIL_REFRESH` がないので、キャッシュはソース（`COPY` の中身）と土台のイメージだけで決まる。ソースを変えれば必ずコンパイルし直され、変えなければ毎回コンパイルしない。
- **限界**: `sigil check` は設定の誤りを見つけるためのもので、悪意のあるコードがいないことの保証ではない。同じユーザーで動くプロセスは、ptrace などで sigil-check の結果を偽れる。
- **`SIGIL_CONTEXT`**: 別の Dockerfile を使うときは、`sigilcheck/` もそのビルドコンテキストに置く必要がある（README）。
- **`go.mod`**: リポジトリには置かず、`WriteContext` が `module sigilcheck` と `go <版>` の 2 行で書き出す（`toolchain` の行は書かない）。版は `embed.go` の定数から取り、書式（`1.N` / `1.N.M`）を確かめてから書く。リポジトリに置くと入れ子のモジュールになり、ホストの `go test ./...`・`go vet`・`gofmt`・govulncheck の対象から外れるため。go の行がルートの `go.mod` と同じことはテストで確かめる。
- **Go の版**: パッチの版までは `.tool-versions` とそろえない。`go` の行で下限（1.27）だけをそろえ、`GOTOOLCHAIN=local` なので、土台の Go が古ければビルドが失敗して気づける。
- **分け方**: 判定（何も表示せず、項目の一覧を返す純粋な関数）、表示（見出し・✓ ✗ !・色・まとめの行）、外とのやりとり（環境変数、ファイルの有無と書き込みの試し、`/proc/self/status`、`gh api`、ツールの版、時刻）を分ける。外とのやりとりは関数フィールドにまとめ、テストでは偽物を差し込む。
- **GitHub のトークン**: `GET https://api.github.com/rate_limit` に `Authorization: Bearer <トークン>` を付けて問い合わせる。
  - URL は固定。リダイレクトはたどらない（`Authorization` を別の場所へ送らないため）。10 秒で打ち切る。本文は読まない。
  - ルート証明書はイメージの `/etc/ssl/certs/ca-certificates.crt` を明示して読む（Go は Linux で `SSL_CERT_FILE` / `SSL_CERT_DIR` を読むので、プロジェクトが渡した証明書で TLS を偽れないようにする）。プロキシは `HTTPS_PROXY` などに従う（証明書を固定しているので、プロキシは中身を偽れない）。
  - HTTP/1.1 に固定する（`TLSNextProto` を空にする）。`GODEBUG=http2debug=2` で、リクエストのヘッダー（トークン）が標準エラーに出るのを防ぐため。
  - エラーは種類（「問い合わせられない」）だけを出し、`err.Error()` は出さない。状態コードは数で判定する。
  - 期限のヘッダーは、`2006-01-02 15:04:05 UTC`（`GMT` も）と、時差を数字で書く形（`-0700`）だけを読む。`time.Parse` の `MST` は知らない略称（`JST` など）を時差 0 として受け入れてしまうので使わない。読めなければ注意にする。残りの日数は秒の差を 86400 で割って切り捨てる（bash 版と同じ）。日付は読み取った結果から作り直して出し、ヘッダーの値をそのまま出さない。
- **「ツール」の欄**: コマンドは PATH で探すが、実行するのは、見つかった場所（シンボリックリンクを解決した先も）がイメージの場所（`/usr/`、`/bin/`、`/sbin/`、`/opt/`、`~/.local/bin/`、`~/.npm-global/bin/`、`~/.local/share/claude/`（Claude Code の本体。`~/.local/bin/claude` のリンク先））にあるときだけ。`~/.local` は永続化しておらず（共有ボリュームは `~/.local/share/nvim` と `~/.local/state/nvim` だけ）、コンテナごとに作り直される。それ以外（プロジェクトのコードが書き込める `~/go/bin` など）にあれば、場所を添えて「実行しない」と出す（数えない）。実行するときは、確かめた解決後のパスをそのまま実行し（確かめたあとで途中のリンクを差し替えられても、別のものが動かないように。`argv[0]` はシェルと同じくコマンドの名前）、作業フォルダを `/` にし（プロジェクトの `go.mod` の `toolchain` や `.npmrc` を読ませない）、環境変数は最小限（固定の `PATH`、`HOME`、`LANG`、`GOTOOLCHAIN=local`、`DISABLE_AUTOUPDATER=1`、`RUSTUP_HOME`、`CARGO_HOME`）だけを渡し（`HOME` は本物ではなく `/nonexistent`。HOME の下の設定から、書き込める場所のコードを実行させないため。HOME に書き込めないと版を出さない wakatime-cli だけは、呼び出しのたびに作って終わったら消す空の一時フォルダ）、トークンなどは渡さない。10 秒で打ち切り、出力は 64 KiB までの最初の 1 行だけを使う（200 文字で切る）。
- **外から来る文字列の消毒**: 表示の層で、パス・環境変数の名前・ユーザー名・ツールの版などをすべて通す。不正な UTF-8 を置き換え、制御文字（C0 / C1 / DEL）と双方向の書式文字を取り除き、長さを切る。sigil-check 自身が付ける色のエスケープだけが端末に届く。
- **想定外の panic**: `main` で recover し、値を含みうるスタックトレースを出さずに ✗ と終了コード 1 にする。
- **色**: 標準出力が端末（`os.ModeCharDevice`）で、`NO_COLOR` がないときだけ付ける。
- **環境変数の除外リスト**: イメージの `ENV` で設定する名前は「持ち込むもの」に出さない。リストが Dockerfile の `ENV` の名前をすべて含むことは、テストで Dockerfile を読んで確かめる（`ENV` を足してリストに足し忘れると、テストが失敗する）。土台のイメージが設定する名前（`PHP_*` など）は手で並べる。

## 12. 構成（builder の裁量で変えてよいが、テストしやすい分け方を保つこと）

```
.tool-versions              golang 1.27.5
go.mod                      module github.com/FrontWorksDev/sigil / go 1.27
main.go                     app.Run の結果で終了コードを決めるだけ
image/
  Dockerfile
  embed.go                  package sigilimage。//go:embed で Dockerfile と sigilcheck/ のソースを持ち、WriteContext(dir) で書き出す
  sigilcheck/               sigil-check（package main。コンテナの中で動く。11 章）
internal/
  config/    .sigil / sigil の解析と統合（純粋関数）
  project/   プロジェクトの特定、危険なパスの拒否、コンテナ名、コンテナ内パス、作業フォルダ
  runner/    外部コマンドの実行（入力・環境変数は明示したときだけ渡す。24 章）
  docker/    run / exec / build / ls の引数組み立てと、終了コードによる状態判定
  approval/  承認記録の読み書きと確認
  secret/    1Password・キーチェーンの参照の解析、優先順位、op run の argv、キーチェーンのパスの確かめと security の出力の解釈
  gitcommit/ sigil commit（設定の点検、メッセージの読み込み、差分の分類、コミットと push の手順）
  gitpath/   git の設定に書かれたパスの解決と、作業ツリーの中（.git の外）かの判定（gitcommit と gitwarn が共有する。25 章）
  gitwarn/   手動の git 操作の危険の検出（git を呼ばず、設定と index を自分で読む）と、注意の文（25 章）
  ui/        演出と、確認の画面の描画
  app/       サブコマンドの振り分けと全体の流れ
Makefile    build / install（~/.local/bin/sigil）/ test / vet
README.md
```

- `go:embed` は親フォルダを参照できないので、`image/` 自体を小さなパッケージにする。書き出すのは埋め込んだファイル（と `sigilcheck/go.mod`）だけなので、`embed.go` やテストはビルドコンテキストに入らない。
- 外部とのやりとりは `app.Deps` にまとめて差し替えられるようにする: コマンドの実行（docker / git / delta。`runner.Runner` 1 つ。標準入力は要る呼び出しだけが明示して渡す。24 章）、キーチェーンを読む `security`、ページャー、`Exec`、`LookPath`、`Getenv` / `Environ`、`Getwd`、`UserHomeDir`、`/dev/tty` を開く関数、端末かどうかの判定（`os.ModeCharDevice` で、標準ライブラリだけで判定）、`Executable`。
- 本物の `Exec` が成功すると戻ってこない。偽物の `Exec` は nil を返すので、呼んだ直後に必ず `return` する。
- `app` は 1 つのパッケージのまま、役割ごとにファイルを分け、テストのファイルも対応させる（issue #24）: `app.go`（使い方、サブコマンドの振り分け `run`）、`settings.go`（設定の読み込み、op run に渡す一時ファイル、承認）、`container.go`（コンテナの作成と既存のコンテナ）、`build.go`、`ls.go`、`stop.go`、`purge.go`、`commit.go`・`commit_hooks.go`（フック）・`commit_diff.go`（差分の表示と delta）・`commit_view.go`（確認の画面に渡す内容）、`keychain.go` / `security.go`（キーチェーン）、`gitwarn.go`（手動の git 操作の注意と、その記録。25 章）、`version.go`、`lore.go`（エラーの見せ方）、`deps.go`（差し替える外部とのやりとり）。

## 13. テストの要件

Docker・git・op・端末がなくても `go test ./...` が通ること。少なくとも次を確認する。

- 設定の解析: 正常系、各種の不正な行（コマンド置換 `$(id)` を含む）、拒否リスト、行番号付きのエラー、重複のまとめ
- 危険なパスの拒否（このとき docker を呼ばない）
- コンテナ名がテストベクトルと一致する
- コンテナ内パス（スペース、`:`、`,`、日本語）と作業フォルダの対応（前方一致だけの別フォルダを含む）
- `docker run` の引数: 隔離のためのオプションがある、ホームや秘密情報のフォルダをマウントしていない、値付きの `-e` がない（`SIGIL_` / `GIT_CONFIG_` を除く）、ポートが 127.0.0.1
- 存在しないコンテナで docker が空行を出す場合の判定（回帰テスト）
- 承認: 端末なし → 中止、`n` → 中止して docker を呼ばない、`y` → 作成して記録、記録済み → 聞かない、内容が変わる → また聞く
- `op run`: 引数とファイルの順序、`SIGIL_INNER=1`、置き換えたあとにコンテナを作らない、`op://` がなければ使わない、`SIGIL_INNER` のときは使わない
- 未設定の環境変数は渡さない
- キーチェーン: 19 章の「テスト」
- 読み取り専用のマウント: 20 章の「テスト」
- プロジェクトごとのボリュームと `sigil purge`: 21 章の「テスト」
- 既存のコンテナ: 実行中は再利用、停止中は start、古い layout はエラー
- 手動の git 操作の危険の注意: 25 章の「テスト」
- `stop`、`-- stop`、`check`、`build` の引数
- 追跡しているファイルに、見えない文字・双方向の書式文字が生のまま入っていない（18 章の「見えない文字がないこと」）
- 埋め込んだビルドコンテキストが書き出される（`Dockerfile`、`sigilcheck/` の `_test.go` 以外のソース、`go.mod`。`go.mod` の go の行がルートと同じ）
- `sigil-check`（11 章）:
  - 判定: 秘密情報のフォルダの見え方（リンク先のないシンボリックリンク、権限のエラーを含む）、`.git` と Neovim の設定への書き込み（作れた・`EROFS`・`EACCES` / `EPERM` / そのほかのエラー・`.git` がファイル（worktree）・フォルダでもファイルでもない）、root かどうか、`CapEff`、`NoNewPrivs`（行がない場合を含む）、除外リストを除いた環境変数の名前
  - GitHub のトークン: 種類（`github_pat_` / `ghp_` / `gho_` / `ghu_` / `ghs_` / その他）、`*ENTERPRISE*` は種類だけ、応答の状態（200 / 401 / 問い合わせられない / その他）、期限（ない・読めない・知らない略称・切れている・7 日以内・8〜90 日・90 日を超える）、`GITHUB_TOKEN` が `GH_TOKEN` と同じ値、`hosts.yml` の `oauth_token`（`GH_CONFIG_DIR` を含む）
  - 問い合わせ（手元の TLS のテスト用サーバーで）: `Authorization` にトークンが入る、リダイレクトをたどらない。表示にトークンの値と期限のヘッダーの生の値が出ない
  - ツールの欄: イメージの外の場所にあるコマンドは実行しない
  - 消毒: ESC・OSC・双方向の書式文字・不正な UTF-8 が表示に残らない
  - 表示: 色あり・`NO_COLOR` の出力を固定する（ゴールデンテスト）。失敗があれば終了コード 1
  - 除外リストが Dockerfile の `ENV` の名前をすべて含む。標準ライブラリしか import していない
- `sigil commit`（17 章）:
  - メッセージのファイル: シンボリックリンク・特殊なファイル・大きすぎるファイル・不正な UTF-8・双方向の書式文字を拒否し、リンク先を読まない。制御文字は取り除かれ、画面にもコミットにも残らない
  - 作業ツリーの中を指す `core.hooksPath` があっても、その hook はホストで実行されない（一時フォルダに作った本物の git リポジトリで、hook が印のファイルを作らないことを確かめる）
  - 作業ツリーの中から読み込まれる git の設定、進行中のマージなど、HEAD のサブモジュール、gitlink の追加・変更、LFS があれば拒否し、コミットしない（サブモジュールの拒否は、入れ子の設定の filter がホストで実行されないことまで確かめる）
  - 確認の画面を出したあとで作業ツリーが変わっても、コミットされるのは画面に出した tree である
  - `n` → コミットしない、端末なし → 中止、HEAD が途中で動いた → コミットしない（index も変えない）
  - upstream がなければ push を聞かない。push を断ればしない
  - 差分・ファイル名・メッセージ・フックの出力に含まれる ESC などが、画面ではエスケープとして出ない
  - フック: あればコンテナで実行し、失敗したらコミット（push）しない。フックの引数・pathspec をシェルの文字列に埋め込まない

## 14. 実機での検証

単体テストのあと、ホストの本物の docker で次を確認する。

ユーザーの既存の Docker 資源は消さない:
- `sigil-*` のコンテナ・ボリュームと、`sigil:latest` イメージは削除も上書きもしない。
- 使うのは `sigil:dev-test` と、一時フォルダのテスト用プロジェクトだけ。

1. `SIGIL_IMAGE=sigil:dev-test ./bin/sigil build` が通る（`image/` に問題があればここで直す）。
2. 一時フォルダに `git init` したテスト用プロジェクトを作り、`SIGIL_IMAGE=sigil:dev-test` で次を確認する:
   - `sigil check` がすべて ✓（sigil-check の結果を報告する）
   - `sigil -- nvim --version`、`sigil -- node --version`、`sigil -- go version`、`sigil -- cargo --version`、`sigil -- php --version`、`sigil -- python3 --version`、`sigil -- uv --version`、`sigil -- wakatime-cli --version`、`sigil -- claude --version`
   - 2 回目の実行で同じコンテナに入る
   - サブフォルダから実行すると、対応するフォルダで動く
   - `sigil stop` で消える
3. `.sigil` に `env SIGIL_TEST_VAR` を書き、ホストで `SIGIL_TEST_VAR=hello` を設定してコンテナを作る → コンテナ内で値が見える。承認のプロンプトは `/dev/tty` が必要なので、ユーザーに cmux のペインで実行・入力してもらう。
4. `sigil commit`（17 章）: テスト用プロジェクトに、作業ツリーの中を指す `core.hooksPath`（husky と同じ形）と、印のファイルを作る pre-commit / commit-msg / pre-push のフックを置き、コンテナの中でメッセージのファイルを書いてから、ホストで `sigil commit` を実行する（`/dev/tty` が必要なので、ユーザーに cmux のペインで実行してもらう）。
   - 印のファイルがコンテナの中でだけ作られ、ホストでは作られない
   - フックが失敗するとコミットされない
   - 読み取り専用の `.git` のままで、フックの中の `git add` などが動く（lint-staged を入れた場合も試し、`git stash` などで `.git` に書こうとして失敗しないかを報告する）
   - push は、テスト用に一時フォルダに作った bare リポジトリに対して行う
5. 読み取り専用のマウント: 20 章の「実機での検証」。
6. プロジェクトごとのボリュームと `sigil purge`: 21 章の「実機での検証」。
7. 手動の git 操作の危険の注意: 25 章の「実機での検証」。
8. Playwright（issue #50）: テスト用プロジェクトで `npm i -D playwright` と `npx playwright install chromium` のあと、headless の Chromium で日本語と絵文字を含むページを開いてスクリーンショットを撮れること（依存関係の不足のエラーが出ず、文字が豆腐にならない）。ブラウザが `~/.cache/ms-playwright` に置かれること。`channel: 'chromium'`（本体の Chromium）でも起動できること。ブラウザの実行ファイルと同梱の `.so` に `ldd` をかけ、`not found` がないこと。
9. 後片付け: 自分が作ったテスト用コンテナ、テスト用プロジェクトのボリューム（`sigil purge` か、名前を確かめたうえでの `docker volume rm`）、`sigil:dev-test` イメージ、一時フォルダだけを消す。`sigil-*` の共有ボリュームは既存のものなので消さない。

`op` を使う流れ（7 章）は実機では確かめず、単体テストで担保する。キーチェーン（19 章）は、一時フォルダに作ったテスト用のキーチェーンで実機でも確かめる（19 章の「実機での検証」）。

## 15. 完了条件

- `go test ./...`、`go vet ./...`、`gofmt -l .` が通る。
- `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64` と `amd64` でビルドできる。
- 14 章の検証結果を報告している。
- `README.md`（日本語）に次を書いている:
  - インストール（Go 1.27.5 を mise で入れる、`make install`）
  - `dev`（devbox）からの移行: 設定ファイル・コンテナ・ボリューム・イメージの名前が変わったことと、その移し方・片付け方。
  - 使い方
  - このリポジトリ自体をホストで動かすことの注意: コンテナ内で編集したら、ホストで `git diff` を確認してからビルドする。
- `Makefile` に `build` / `install`（`~/.local/bin/sigil`）/ `test` / `vet` がある。
- `docs/SPEC.md` を削除し、仕様はこの設計書に一本化されている。
- 18 章の CI が PR で通る。

## 16. 表示（演出）

issue #3。待ち時間のある処理で何が起きているかを見せ、使っていて楽しい見た目にする。描画は `internal/ui` に置き、標準ライブラリと ANSI エスケープだけで書く。

### 表示モード

| モード | 条件（上から順に判定） | 表示 |
|---|---|---|
| Plain | 標準エラーが端末でない / `SIGIL_PLAIN` が空でも `0` でもない / `TERM=dumb` | 演出なし。今までどおりの素のテキスト |
| Mono | `NO_COLOR` が空でない | 動きはあるが、色・太字などの SGR を出さない |
| Color | それ以外 | すべて |

- 端末の大きさは `TIOCGWINSZ` で問い合わせる（cgo なし）。演出は標準エラーの端末で、`ls` / `help` は標準出力の端末で測る。描き始めたあとの大きさの変更には追従しない（決定事項を参照）。幅 75 未満、または高さが魔法陣に足りないときは、魔法陣を省いて 1 行のスピナーにする。
- 外周の文字は既定でルーン文字（古フサルク）。`SIGIL_GLYPHS=greek` でギリシャ文字にする（ルーン文字のないフォント向け）。
- `SIGIL_PLAIN` / `SIGIL_GLYPHS` は `config.deniedEnvs` に入れる。`NO_COLOR` と `TERM` は入れない（決定事項を参照）。

### 守ること

- 演出は標準エラーにだけ出す。標準出力には何も足さない（`sigil -- go test ./... | ...` を壊さないため）。
- **`syscall.Exec`（docker exec / op run）の直前に、必ず端末を元に戻す**（行の消去、SGR のリセット、カーソルの表示）。Neovim や Claude Code の画面を壊さないため。描画中に SIGINT / SIGTERM を受けたときも、元に戻してから本来の動作（終了）にする。無視された状態で起動されたシグナル（`nohup` など）は受け取らない（無視を外さない）。
- 描画中は、docker の標準エラーをバッファにためて、描画を終えてから表示する（画面が崩れないように）。
- 既存のコンテナに入るときに、待ち時間を足さない。
- 判断の画面（`.sigil` の承認、`sigil commit` の確認）は、色・枠・記号で見やすくするが、動きは付けない。動きは、答えを受け取ったあとの処理にだけ付ける。入力を待つ行を描き直すと、打った文字とぶつかって崩れるため。また、画面を少しずつ出すと待ち時間が増えるため。
  - 意味を色だけで伝えない。`+` / `-`、`⚠` などの記号と言葉を必ず添える（Mono や色覚の違いでも読めるように）。
  - 用語には、今までどおり実際の意味を添える。
- 画面に出すプロジェクト名などから、制御文字を取り除く（フォルダ名で端末を操作されないように）。
- コンテナが書いた内容（差分、ファイル名、コミットメッセージ、フックの出力）は、制御文字を見える形（`^[`、`<U+202E>` など）に置き換えてから、sigil 自身が色を付ける。git などが付けた色（`--color` の出力）はそのまま流さない。コンテナの ESC が混ざると、偽の表示を作れるため。

### 場面

- **コンテナの作成**: バナー（`SIGIL`、キャッチコピー「seal your code, guard your keys」）→ 左に回り続ける魔法陣、右に段階の一覧 → 完了の瞬間に魔法陣が白く明滅 → 結果の枠 → 「領域へ入ります」。
  - `docker run`（と WakaTime の設定）を別の goroutine で動かし、終わるまで描き続ける。待ち時間を足すことはしない。ただし、完了の明滅（3 回、約 0.5 秒）の分だけは待つ（決定事項を参照）。
  - 段階: 契約を読み解く → 禁書庫から召喚する → 禁忌の扉を閉ざす → 権能を剥奪する → 結界を張る → 領域を展開する。最後以外は、描き始めた時点で済んでいる（✔）。op run を使っていなければ「禁書庫から召喚する」は省略の表示。前半が一瞬で済む見え方は、実機で見てから見直す。
  - 失敗したら、その段階に ✗ を付け、ためていた docker の標準エラーを出してから、エラーにする。
- **停止中のコンテナ**: 1 行のスピナー（領域の再展開）のあと、入る 1 行。
- **既存のコンテナに入る**: 待たずに 1 行だけ出す（`⟡ 領域 <name> に入ります`）。
- **`sigil build`**: バナー → 魔法陣と段階の一覧（素材を集める → 紋章を鋳造する `[k/M] <手順>` → 紋章を刻む）と進み具合のバー → 完了の 1 行（経過時間つき）。
  - `--progress=plain` を足して出力を読む（`docker.BuildWatcher`）。Dockerfile の中身には依存せず、手順の数がいちばん多いステージを最終ステージとみなし、その済んだ手順（`DONE` / `CACHED`）の数で進み具合を出す。
  - docker のログはすべてためておき、成功したら捨て、失敗したらそのまま全部見せる。
  - 1 ステージの Dockerfile では手順にステージ名が付かない（`[2/3] RUN ...`）ので、名前がなくても読む。
  - 利用者が `--progress` / `-q` を指定したとき、`DOCKER_BUILDKIT` が偽（docker と同じく `strconv.ParseBool` で読み、`0` / `false` など）のときは、演出せず今までどおりそのまま流す。
- **`sigil ls`**: 標準出力が端末のときだけ、`docker ps` をタブ区切りで読み、状態ごとに印と色を付けて出す（● 展開中 / ○ 停止中 / ◐ 休止中）。パイプやリダイレクトでは、今までどおり `docker ps` の表をそのまま出す。
- **`sigil help`**: 標準出力が端末のときだけ、説明の前にバナーを付ける。
- **`sigil check`**: 整形は `sigil-check` の側で行う。見出しは世界観の言葉に普通の言葉を添え（例: `■ 禁忌の扉 ── ホストの秘密情報が見えないこと`）、最後に「結界は完全です」/「結界に綻びがあります」と、項目の数を出す。色は、標準出力が端末で `NO_COLOR` がないときだけ付ける。ホストが Color でないとき（`NO_COLOR`、`SIGIL_PLAIN`、パイプ）は、`sigil check` に限って `docker exec -e NO_COLOR=1` を渡す（値は秘密ではないので、コマンドラインに載せてよい）。

### 用語

| 実際の処理 | 用語 |
|---|---|
| コンテナ | 領域 |
| コンテナを作る / 既存のコンテナに入る / 停止中のコンテナを起動 | 領域展開 / 領域に入る / 領域の再展開 |
| `sigil stop` / `sigil ls` / `sigil check` / `sigil build` | 領域解除 / 展開中の領域 / 結界の点検 / 紋章の鋳造 |
| 隔離（cap-drop、マウントの制限） | 結界 |
| イメージ | 紋章 |
| `.sigil` / `.env` の承認 | 契約 |
| 渡す環境変数 / ポート | 持ち込むもの / 門 |
| 読み取り専用でマウントするフォルダ（20 章） | 写本 |
| プロジェクトごとのボリューム（21 章） / `sigil purge` | 領域の残響 / 領域の浄化 |
| Claude Code の共通の設定（22 章。`/etc/claude-code` に読み取り専用で配るもの） | 神託（「神託が届きません」「神託が歪められました」） |
| 1Password（op run） | 禁書庫（「禁書庫から召喚する」） |
| `~/.ssh` などを渡さない / 権限を落とす | 禁忌の扉を閉ざす / 権能の剥奪 |
| 古い layout のコンテナ | 旧き紋章の領域 |
| GitHub のトークン（`sigil check` の見出し） | 外界の鍵 |
| `sigil commit` / コミット | 刻印の儀 / 刻印 |
| コミットメッセージ（とそのファイル） | 銘 |
| フック（コンテナで実行） | 試練 |
| push / push 先 | 解き放つ / 外界 |

分かりやすさを優先する場面:

- **エラー**: 1 行目は世界観の言葉、2 行目に普通の言葉での説明と対処を書く（`loreError`）。2 行目は今までのメッセージそのままで、`sigil: ` の幅だけ字下げする。すでに言葉が添えてあるエラーを外側で包むときは、内側の言葉を優先する。
  ```
  sigil: 紋章がありません
         イメージ sigil:latest がありません。先に sigil build を実行してください
  ```
- **注意と案内**: 用語だけで書き、実際の意味を括弧で添えることはしない（例: `禁書庫から召喚します`、`領域 <name> を解除しました`）。括弧の中が本当の理由になる場合は、文に組み込む（例: `注意: op が見つからないので、禁書庫を開けません。op:// の参照は読み込みません`）。
- **承認の画面**: 枠で囲み、見出し（`⟡ 契約の確認`）と、区分ごとの印と色を付ける。動きは付けない。用語の横に実際の意味を必ず添え、値の列をそろえる（例: `持ち込むもの（ホストの環境変数）  DATABASE_URL`）。答えを読むところは今までどおり（`/dev/tty` から 1 行）。承認したあとは、今までどおり領域展開の演出に続く。Plain では今までどおりの素のテキスト、Mono では色を付けない。
- **`--help`**: 普通の説明を主にし、用語は〔〕で添える程度にする。用語の対応表は載せない（メッセージの側で、用語には必ず意味が添えてあるので冗長になる）。
- 承認の記録を「聖櫃」と呼ぶ案は、使わない（検討中のため）。

## 17. sigil commit

issue #13。コンテナの `.git` は読み取り専用（8 章）なので、コンテナの Claude Code はコミットできない。コンテナが用意したメッセージで、ホストの sigil が、利用者の確認のうえでコミットと push をする。コミットと push は、ホストの git と、利用者自身の設定・認証（`~/.ssh`、署名）で行う。コンテナが書けるのは、作業ツリーとメッセージのファイルだけ。

### 前提: 作業ツリーの中にあるものは、すべて信頼できない

コンテナは作業ツリーを自由に書き換えられ、`sigil commit` の確認の最中にも動いている。そこで次を守る。

- **ホストでフックを実行しない**。husky などは `.git/config` の `core.hooksPath` を作業ツリーの中（`.husky/_` など）に向けているので、ホストの git がそのまま実行すると、コンテナが仕込んだコードがホストで動く。`.git/hooks/` に置かれたフックも、中から作業ツリーのコード（`node_modules`、`.pre-commit-config.yaml` など）を呼ぶ形が多いので、同じく実行しない。フックは代わりにコンテナで実行する（下の「フック」）。
- **見せたものと、コミットするものを一致させる**。確認のあとで `git add` すると、そのあいだにコンテナが書いた変更が紛れ込む。先に tree を確定して見せ、その tree をコミットする。
- **コンテナが書いた内容は、画面に出す前に制御文字を処理する**（16 章）。

### 流れ

1. **前提を確かめる**。標準入力と標準出力が端末であること。プロジェクトが git リポジトリで、HEAD がブランチを指していること（まだコミットがないブランチでもよい）。満たさなければエラー。
2. **拒否する条件を調べる**（下の「拒否する条件」）。1 つでも当てはまれば、理由を出して終了する。
3. **銘（メッセージのファイル）を読む**（下の「メッセージのファイル」）。
4. **pre-commit の試練**: フックがあれば、コンテナで実行する。失敗したら、フックの出力を見せて終了する。
5. **tree を確定する**。本人だけが読める一時フォルダ（`$TMPDIR/sigil-commit-*`、0700）に、本物の index を写し（更新時刻も引き継ぐ。最初のコミットで HEAD がないときは写さず、空の index から始める。利用者が add 済みの別のファイルが紛れ込まないように）、`GIT_INDEX_FILE` でそれを指して、`git reset -q HEAD -- :/`（HEAD にそろえる。ファイルの状態の記録は残るので、全部を読み直さずに済む。パスを付ける形にするのは、付けない `git reset` が本物の `ORIG_HEAD` と reflog に書くため）→ `git add -A -- <add の pathspec>` → 銘のファイルを一時 index から戻す（HEAD があれば `git reset -q HEAD -- ':(top,literal).sigil-commit'`、なければ `git rm --cached -q --ignore-unmatch -- ':(top,literal).sigil-commit'`）→ `git write-tree` を行う。pre-commit のフックが作業ツリーを整形していれば、整形後の内容がここで入る。銘のファイルを `add` の除く指定（`:(exclude)`）で外さないのは、`.gitignore` 済みのファイルを pathspec で名指しすると、除く指定でも `git add` が「無視されたパス」として失敗するため（README で `.gitignore` に入れるよう勧めているので、普段の使い方そのもの）。戻す手順は、無視されていても、追跡されていても（HEAD の内容のまま）、なくても失敗しない。
6. **prepare-commit-msg / commit-msg の試練**: フックがあれば、コンテナで実行する。フックが銘を書き換えたら、3 と同じ検査をやり直す。
7. **確認の画面を出す**（下の「確認の画面」）。答えは `y` / `n` / `d`。`d` なら全差分をページャーで見せ、もう一度聞く。`y` / `Y` / `yes` / `YES` 以外は中止（コミットしない）。
8. **刻印する**。`git commit-tree <tree> [-p HEAD] -F -`（銘は標準入力から渡す）で commit を作り、`git update-ref -m "commit (sigil): <件名>" <ブランチ（refs/heads/<name>）> <新> <旧>` で、HEAD が 1 のときから動いていないことを条件にブランチを進める。動いていれば（別の端末でコミットされたなど）、エラーにして index も変えない。そのあと本物の index で `git reset -q -- <add の pathspec> ':(exclude,top).sigil-commit'` を行い、コミットした分を HEAD にそろえる（pathspec の外の、利用者が add してあった状態は残す）。`reset` は `.gitignore` の影響を受けないので、ここでは除く指定を使う。銘のファイルはコミットしていないので、利用者が add してあった銘のファイルの変更を消さないため。
9. **銘のファイルを消す**。
10. **push を確かめる**（下の「push」）。

### コマンドの引数

- `sigil commit`: 変更のあるものすべて（追跡していない、無視されていないファイルを含む）をコミットする。add の pathspec は `:(top)`（最上位の全体）。銘のファイルは add のあとで戻す（5）。`top` を付けるのは、コンテナの pre-commit で `add` するときも、cwd に左右されないため（`:(top).` は `.` という名前として読まれ、何にも一致しないので使わない）。
- `sigil commit -- <path>...`: 指定したものだけ。add の pathspec は `:(top,literal)<path>...`（最上位からのパスが `.` なら `:(top)`）。`literal` を付け、glob として読まない（`a[b].txt` が `ab.txt` まで拾うと、確認の画面の範囲と違うファイルが入るため）。ホストの `add`、コンテナの pre-commit の `add`（と、そのあとの銘のファイルを戻す手順）、刻印後の本物の index の `reset`（こちらは除く指定を足す。8）のすべてで同じものを使う（コードでは `AddPathspec` 1 か所で作る）。確認の画面には magic を付けない素のパスを出す。これは端末の前にいる利用者が打つものなので、信じてよい。**コンテナが指定したファイルの一覧は使わない**（`.github/workflows` などを紛れ込ませられないように）。
- `<path>` は git と同じく、今いるフォルダ（リンクを解いたもの）からのパスとして読み、最上位からのパスに直して使う（ホストの git は `-C <root>` で呼ぶため）。プロジェクトの外を指すもの（`../..` など）はエラー。
- `:` で始まる指定（pathspec の magic、`:(top)` や `:!` など）は受け付けない。銘のファイルを外す指定や、今いるフォルダからという決まりをすり抜けられるため。
- 最上位からのパスが銘のファイルそのもの（大文字と小文字は区別しない）なら、「銘のファイルで、コミットには含めません」とエラーにする（黙って外すと「刻むものがありません」などの紛らわしい結果になるため）。
- 銘のファイルは、どちらの場合も必ずコミットから外す。追跡されていたら注意を出す（刻印のあとに消すので、作業ツリーに追跡されたファイルの削除が残ることも添える）。
- push の URL（`git remote get-url --push`）は、画面に出すときも、コンテナの pre-push のフックに渡すときも、URL の形なら userinfo（`user:token@`）を取り除く。scp の形（`git@host:path`）の user は秘密ではないので残す。本物の push はリモートの名前で行う。

### ホストの git の呼び出し

すべての呼び出しに次を付ける。どれも、作業ツリーから来た内容でホストのコマンドを動かさないため。

```
git -C <root> -c core.hooksPath=/dev/null -c core.fsmonitor=false -c submodule.recurse=false -c diff.ignoreSubmodules=all ...
```

- `commit-tree` / `update-ref` はフックを実行しないが、ほかの呼び出しのため、それでも付ける（`-c` は子の git にも引き継がれる）。
- 差分の表示は `--no-color --no-ext-diff --no-textconv -z` で取る。textconv と外部の diff は、コンテナが書いた内容をホストのプログラムで処理することになるため。ファイル名は `-z` で読み、git による引用（`core.quotePath`）に頼らず、sigil が処理する。
- `commit-tree` は `commit.gpgSign` を読まない（`git commit` だけが読む）。そこで sigil が刻印の直前に `git config --type=bool --default=false --get commit.gpgSign` を読み、true なら `commit-tree` に `-S` だけを付ける。鍵・形式・署名のプログラム（`user.signingKey`、`gpg.format`、`gpg.ssh.program` など）は指定せず、`-c` でも上書きせず、利用者の設定のまま git に読ませる。真偽値として読めない値は、黙って署名なしにせず、エラーで止める。読むのは 2 の確かめ（`Inspect`）の直後で、フックを動かす前・確認を聞く前（値がおかしいときに、フックと確認を無駄にしないため）。
- ホストの git には、PATH から空の項目・相対パス・プロジェクトの中を指す項目（リンクを解いた先も見る）を外したものを渡す。git は `-C <root>` で動くので、相対パスや空の項目はプロジェクトの中から探され、コンテナが置いたプログラムが、署名のプログラム（`ssh-keygen`・`gpg`）、push の `ssh`、filter のコマンドとしてホストで動いてしまう。sigil 自身が git・delta・less を探すときは、Go の `exec.LookPath` が相対パスの結果を拒否するが、プロジェクトの中を指す絶対パスの項目（direnv の `PATH_add bin` など）は防げない（以前からの残り。この変更では扱わない）。
- 署名するときは、刻印の前に「1Password などの承認の画面が出たら、承認してください」と知らせる（Plain でも同じ）。承認を待つあいだ、何も出ていないと固まって見えるため。署名のときに pinentry や 1Password の確認が出ることがあるので、8 の手順は演出を描かずに行う。
- 署名に失敗したら（承認を拒んだ、時間切れなど）、`update-ref` も index の整理も push もせずに止める。`commit-tree` の標準エラーは（制御文字を処理したうえで）そのまま見せ、エラーの文では繰り返さない。承認を拒んだのか設定の誤りなのかは sigil には分からないので、両方の対処を示す。銘のファイルは残るので、そのままやり直せる。
- `git add` は、利用者の全体設定にある filter（`.gitattributes` で指定されたもの）を実行する。これは利用者が入れた道具なので許す（LFS は下のとおり拒否する）。
- これらの git の実行は、`app.Deps` を通して差し替えられるようにする（環境変数と標準入力を渡せるもの。`GIT_INDEX_FILE` と銘のため）。

### 拒否する条件

- **作業ツリーの中から読み込まれる設定がある**。`git config --show-origin --list` の読み込み元に、作業ツリーの中（`.git` の外）のファイルがあれば拒否する（`[include] path = ../.gitconfig` など）。コンテナが設定を書き換えられると、`core.sshCommand`、`gpg.program`、`credential.helper` などで、ホストでコードを実行できる。`-c` で 1 つずつ打ち消すことはできない。`include.path` と `includeIf.*.path` は、値を解決して（先頭の `~/` はホーム、相対パスは書かれたファイルのあるフォルダから）、作業ツリーの中（`.git` の外）を指すなら、ファイルがまだなくても拒否する（のちに作られると読み込まれるため）。見かけのパスと、リンクを解いたパスのどちらかが中なら拒否する。
- **`.git` が `<Root>/.git` の本物のフォルダでない**。GitDir と CommonDir がどちらも `<Root>/.git`（リンクを解いて比べる）で、それが `lstat` でフォルダ（リンクや gitfile でない）でなければ拒否する。リンクされた worktree と `--separate-git-dir` は対応しない（手動でコミットしてもらう）。`.git` が作業ツリーの中を指す gitfile だと、「`.git` の中の設定は安全」という前提が崩れるため。Root が `git rev-parse --show-toplevel` と違うときは、呼び出しの誤りとしてエラーにする。
- **進行中の操作がある**。`MERGE_HEAD`、`CHERRY_PICK_HEAD`、`REVERT_HEAD`、`rebase-merge/`、`rebase-apply/` があれば拒否する。`commit-tree` では、マージの親などを正しく残せないため。
- **HEAD にサブモジュール（gitlink）がある**。2 の段階で、`add` より前に `git ls-tree -r -z --full-tree HEAD` を調べ、mode 160000 のものが 1 つでもあれば、変更がなくても「サブモジュール（gitlink）を含むリポジトリには対応していません。手動でコミットしてください」と出して拒否する。5 の `git add -A` は、サブモジュールの作業ツリーを調べるために、その中で git（`status`）を動かす。その子の git は入れ子のリポジトリの設定と `.gitattributes` を読むが、それはコンテナが書ける場所にある（`sub/.git/config` を書く、`sub/.git` の gitfile を差し替える）。`filter.<x>.clean` などがホストで実行され、`-c` の上書きでは防げない（キーの名前をコンテナが決められるため。git 2.56.1 で再現した）。
- **gitlink の追加・変更がある**。確定した tree と HEAD の差分に mode 160000 の追加・変更があれば拒否する。コンテナが作った入れ子のリポジトリ（`sub/.git/config`）は、のちにホストの git が中の設定（fsmonitor など）を読むきっかけになる。
- **LFS を使っている**。確定した tree に入るパス（削除を除く）を `git check-attr -z --stdin filter` に渡し、`lfs` になるものがあるか、作業ツリーの最上位に `.lfsconfig` があれば、「LFS のリポジトリには対応していません。手動でコミット・push してください」と出して終了する。LFS の実体は pre-push のフック（ホストの `git lfs`）で送られるので、フックを止めると届かない。ホストで `git lfs push` を呼ぶと、作業ツリーの `.lfsconfig` を読むことになる。`check-attr` は 2 回呼び、どちらかが `lfs` なら拒否する。1 回目は `--source=<確定した tree>` で、tree に入っている属性を読む（`add` のあとにコンテナが作業ツリーの `.gitattributes` を書き換えても、コミットする tree で判断するため）。2 回目は作業ツリー（と一時の index）で読む（`.gitignore` 済みで tree に入らない `.gitattributes` も、`add` のときには git が従っていたため）。
- **フックの場所がプロジェクトの外にある**（下の「フック」）。
- **`.git` がコンテナから書ける**（25 章）。ホストの git を呼ぶ前に、`docker ps` でこのプロジェクトのコンテナを調べ、ラベル `sigil.git=0`（`.git` なしで作った）で今は `.git` がある、またはラベルのない古いコンテナで `.git` の読み取り専用のマウントがない（確かめられないときも）なら拒否する。上の拒否はすべて「`.git` の中は安全」を前提にしていて、書ける `.git` では、コンテナが `.git/config` に書いた `filter.<x>.clean` や `core.sshCommand` がホストの git で動くため。docker がない・コンテナがない・docker に問い合わせられないときは確かめられないので、今までどおり進める（フックのないリポジトリは docker なしでコミットできるようにしているため。25 章「受け入れるリスク」）。
- **コミットするものがない**（確定した tree が HEAD と同じ）。「刻むものがありません」と出して終了コード 1。

### メッセージのファイル

- 場所: プロジェクトの最上位の `.sigil-commit`。コンテナの Claude Code が書く。利用者のプロジェクトの `.gitignore` に入れてもらう（README とひな形に書く）。sigil は `.gitignore` を書き換えない。
- 読み方: `O_NOFOLLOW` で開いてから `Fstat` で確かめる。シンボリックリンク、通常のファイル以外、64KiB を超えるものは拒否する（確かめてから開くまでの差し替えも防ぐ）。上限を超えて読まない。
- 検査: 正しい UTF-8 であること。双方向の書式文字（U+202A〜U+202E、U+2066〜U+2069、U+200E、U+200F、U+061C）があれば拒否する（画面の見た目と、コミットされる文字の並びを変えられるため）。
- 整形: 先頭の BOM と CR を取り除き、`\n` と `\t` 以外の制御文字（C0、DEL、C1）を取り除く。`#` で始まる行は git のようには消さない（見せたとおりにコミットするため）。前後の空行を落とす。整形のあとで空なら、「銘がありません」とエラー。
- **コミットするのは、整形して画面に出した内容**。メモリから標準入力で渡し、ファイルを読み直さない。

### フック

フックの中身はプロジェクトのコードなので、コンテナで実行する。コンテナが結果を偽っても、フックは品質の関所なので、セキュリティ上は何も失わない。

- **対象**: pre-commit、prepare-commit-msg、commit-msg、pre-push。post-commit などは実行しない（関所ではないため）。
- **場所**: ホストで、設定ファイルの `core.hooksPath`（相対パスは作業ツリーの最上位から。空の値は最上位。`~user/` と `%(prefix)/` は対応しない）から求めたフォルダ。なければ `.git/hooks`。`git rev-parse --git-path hooks` は使わない（sigil は常に `-c core.hooksPath=/dev/null` を付けて git を呼ぶので、答えが変わってしまうため）。プロジェクトの中（`.git/hooks` を含む）なら、コンテナ内のパスに読み替える。プロジェクトの外（全体設定の `core.hooksPath` など）はコンテナから見えないので、フックがあれば拒否する。
- **あるかどうか**: ホストで、そのフォルダにその名前の実行できるファイルがあるかで判定する。1 つもなければ docker を使わない。
- **コンテナの状態**: フックがあるのにコンテナが実行中でなければ、「sigil で領域を開いてから、もう一度実行してください」とエラー。
- **実行のしかた**: `docker exec -i -w <コンテナ内の最上位> <name> sh -c '<sigil が持つ固定のスクリプト>' sh <フックのパス> <引数...>`。フックのパス・pathspec・リモート名などは位置引数で渡し、**シェルの文字列に埋め込まない**。
  - コンテナの `.git` は読み取り専用なので、スクリプトは `mktemp` で一時の index と object のフォルダを作り、`GIT_INDEX_FILE`、`GIT_OBJECT_DIRECTORY`、`GIT_ALTERNATE_OBJECT_DIRECTORIES=<.git の objects>` を設定してから、本物の index を写して `git reset -q` → `git add -A -- <add の pathspec>` → 銘のファイルを戻す（5 と同じ。HEAD の有無はスクリプトの中で判断する）を行い、フックを実行する。フックの中の `git add` などは、この一時の場所に書く。
  - prepare-commit-msg / commit-msg: 銘を標準入力で渡し、スクリプトが一時ファイルに書いてからフックに渡す。フックの出力は標準エラーに回し、フックのあとの銘を標準出力に出す。ホストはこれを 3 と同じく検査する。
  - pre-push: 引数は `<リモート名> <URL>`、標準入力は `<local ref> <local sha> <remote ref> <remote sha>` の 1 行。新しい commit はホストの `.git/objects` にあり、コンテナにも見えている。
- **出力**: 描画中はためておき、成功したら捨て、失敗したら制御文字を処理して全部見せる（`sigil build` と同じ）。
- 確認の画面に、実行したフックの結果（✔ / ✗）と、「ホストでは hooks を実行していません」を出す。

### 確認の画面

標準エラーに出す。枠と色で飾るが、動きは付けない（16 章）。上から次の順。

1. 見出しの枠: `⟡ 刻印の儀 ── コミットの確認`、ブランチ、HEAD の短いハッシュと件名、pathspec（指定したときだけ）。
2. **刻むもの（コミットに含まれるファイル）**: 確定した tree と HEAD の差分の、すべてのファイル。状態ごとの印・言葉・色（`+ 追加` 緑、`~ 変更` 黄、`- 削除` 赤、`→ 名前の変更` シアン）と、増減の数とバー（`+12 -3 ████▌`）。バイナリは大きさを出す。判断の画面では、内容（パス、銘、理由、push 先、参照）を切り詰めず、端末の幅で折り返す。
3. **⚠ 確かめてほしいもの**（あるときだけ。赤い枠で、ファイルごとに理由を添える）:
   - CI（`.github/`、`.gitlab-ci.yml`、`.circleci/`）: 「GitHub などで実行されます」
   - 秘密らしいもの（`.env`、`.env.*`、`*.pem`、`*.key`、`id_rsa*`、`id_ed25519*`）
   - git の動作を変えるもの（`.gitignore`、`.gitattributes`、`.gitmodules`、`.lfsconfig`）
   - フック（フックのフォルダ、`.husky/`、`.pre-commit-config.yaml`、`lefthook.yml`）: 「ほかの人の環境や CI で実行されます」
   - sigil の設定（`.sigil`）
   - 実行権限が付くもの、シンボリックリンク（リンク先を添える）、1MiB を超えるもの
4. **銘（コミットメッセージ）**: 件名を太字、本文を字下げして出す。件名が 72 文字を超えれば注意を添える。
5. **試練（フック）**: 実行したものの ✔ / ✗。「ホストでは hooks を実行していません」。
6. 問い: `sigil: この内容で刻印する（コミットする）なら y、差分を見るなら d を入力してください [y/N/d]`。答えは `/dev/tty` から 1 行読む。

- `d` の全差分は、ホストに `delta` があり、色を付けるモード（`NO_COLOR` も `SIGIL_PLAIN` もなく、標準エラーが端末）なら delta で整形する。まず行ごとに制御文字を見える形に置き換え（改行とタブは残す）、`delta --no-gitconfig --paging=never --line-numbers` の標準入力に渡す（絶対パスで呼び、tty は引き継がず、環境変数は `DELTA_FEATURES=`（空）を子プロセスにだけ足す）。`--no-gitconfig` は、利用者の git config の `[delta]` を読ませないため。`DELTA_FEATURES` を空で上書きするのは、`DELTA_FEATURES=hyperlinks` などが `--no-gitconfig` でも効くため（実機で確認）（`hyperlinks` が有効だと、コンテナが決めたファイル名が OSC 8 のリンクになり、macOS で `.command` などをクリックすると実行されうる）。出力は delta 自身の SGR と `ESC[K` だけのはずなので、それ以外の制御（OSC・BEL・C1 制御・不正な UTF-8 など）を含んでいたら捨てて、組み込みの表示に戻す（`less -R` は OSC 8 を生で通すため）。delta が見つからない・失敗したときも、下の組み込みの表示に戻す（失敗したとき・出力を捨てたときは `sigil: 注意:` の行を 1 行出す）。Plain / Mono でも組み込みの表示を使う。
- 組み込みの表示は、制御文字を処理したうえで sigil が色を付ける（追加は緑、削除は赤、hunk の見出しはシアン、ファイルの境目は枠）。ページャーは `less -R -S`（標準入力から渡し、出力は標準エラーの端末）。`-R` を付けてよいのは、残っているエスケープが sigil の付けたものだけだから。`less` がなければ、そのまま出す。
- Plain では、記号と言葉だけの素のテキスト。Mono では色を付けない。

### 刻印のあと

- 刻印（8）は、署名の確認が端末に出ることがあるので、描画せずに行う。済んだら、完了の明滅（作成時と同じ、約 0.5 秒）とともに結果の枠を出す: `✔ 刻印しました`、ブランチ、短いハッシュ、件名。
- フックをコンテナで実行するあいだ（4、6、push の前）は、実際の待ち時間なので、魔法陣と段階の一覧（またはスピナー）を描く。段階の例: 試練に挑む（pre-commit）→ 紋様を写し取る（tree の確定）→ 銘を検める（commit-msg）。

### push

- upstream（`@{u}`）がなければ聞かない。「upstream がないので解き放ちません。`git push -u <remote> <branch>` を手動で実行してください」と案内する。push 先を推測しない。
- あれば、push 先を見せる: リモート名、push の URL（`git remote get-url --push`。制御文字を処理する）、ブランチ（`branch.<name>.merge`）、送る commit の数。
- `sigil: 外界へ解き放つ（push する）なら y を入力してください [y/N]`。`/dev/tty` から読む。
- 送る commit の数、pre-push の標準入力の local sha、push するものは、すべて刻印したコミットの id にそろえる（HEAD は読まない）。
- `y` なら、pre-push のフックがあればコンテナで実行し、失敗したら push しない。続けて `git ... push --no-verify --recurse-submodules=no <remote> <刻印したコミットの id>:<merge の ref>` を実行する。`HEAD` を送ると、確認や pre-push のあいだに HEAD が動いたとき、利用者が見ていないコミットまで送ってしまうため。`--recurse-submodules=no` は、利用者の全体設定（`push.recurseSubmodules`）があっても、サブモジュールの中で git を動かさないため。SSH のパスフレーズなどを端末で聞かれることがあるので、描画はせず、git の出力はそのまま流す（相手は利用者が設定したリモートで、コンテナではない）。
- 断られたら push せず、コミットは残す。push に失敗しても、コミットは残し、その旨を出して終了コード 1。

## 18. CI（GitHub Actions）

issue #5。sigil はホストで動く唯一の信頼された道具なので、CI もサプライチェーン攻撃を前提に組む。

### ワークフロー

| ファイル | きっかけ | すること |
|---|---|---|
| `.github/workflows/ci.yml` | main への push、`pull_request` | テスト・静的検査・ビルド・外部モジュールがないことの確認・Codecov への送信 |
| `.github/workflows/vulncheck.yml` | main への push、`pull_request`、週 1 回の `schedule`、`workflow_dispatch` | govulncheck だけ |

- **ci.yml の test**: `ubuntu-latest` と `macos-latest` で回す（大文字小文字を区別しないファイルシステムなど、macOS でしか意味を持たないテストがあるため）。
  - `go test -race -coverprofile=coverage.out ./...`、`go vet ./...`、`gofmt -l .` の出力が空であること。
  - `-race` は cgo を使うが、テストのときだけ。sigil 本体のビルドは `CGO_ENABLED=0` のまま（3 章）。
- **見えない文字がないこと**（issue #28）: ルートのパッケージのテスト（`hiddenchars_test.go`）で、`git ls-files -z` が出す追跡しているファイルを読み、U+061C、U+200B〜U+200F、U+2028〜U+202E、U+2060〜U+2064、U+2066〜U+2069、U+FEFF が生のまま入っていれば失敗させる。
  - 理由: 双方向の書式文字などがソースにあると、GitHub の差分で行の見た目が並べ替わり、悪意のある変更（Trojan Source）と見分けにくくなる。表示の偽装を確かめるテストのために書いた文字が、Edit / Write で実際の文字になることがある（CLAUDE.md の作業環境の注意）。
  - テストでは `"\u202e"` のようなエスケープで書き、Markdown では `\u202e` の形の文字列で書く。
  - CI の段階ではなく Go のテストにするのは、手元の `make check` でもコミットの前に気づけるようにするため。ci.yml を変えないので、`actions.lock` も変わらない。
  - 読むのは追跡しているファイルだけ（追跡していない `.env` などは開かない）。失敗の表示は `パス:行 U+XXXX` だけにし、行の中身は出さない。git が動かない・一覧が読めないときは、確かめられないので失敗にする。
- **ci.yml の build**: Linux のランナーから `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64` と `amd64` で `go build -trimpath` する。
- **外部モジュールがないこと**: `go list -m all` の出力が `github.com/FrontWorksDev/sigil`（このモジュール自身）だけであることを確かめる。`go.mod` を grep するより、Go 自身の解釈で見るほうが確実なため。
- **Codecov**: ubuntu の `coverage.out` だけを送る。`CODECOV_TOKEN` は Secrets に入れる。フォークからの PR には Secrets が渡らないので、トークンなしでの送信（公開リポジトリで使える tokenless upload）に任せる。`pull_request_target` は使わない（フォークのコードに Secrets を渡すため）。Dependabot の PR も `CODECOV_TOKEN` が空になるが、フォークではないのでトークンなしの送信に切り替わらず、Codecov に断られる。Actions の更新だけなので、カバレッジは要らないものとし、`fail_ci_if_error: false` で CI は通す。codecov-action は実行時に Codecov の CLI を別にダウンロードし、これはロックファイルで固定されないので、action の入力で CLI の版も固定する。この版は Dependabot では上がらないので、手で上げる（四半期に 1 回を目安にする）。README にバッジを付ける（公開リポジトリなので、表示用のトークンは付けない）。
- **govulncheck**: `go install golang.org/x/vuln/cmd/govulncheck@<版>` で版を固定して入れ（`@latest` にしない）、`govulncheck ./...` が脆弱性を見つけたら失敗させる。darwin/arm64・darwin/amd64・linux を対象に調べる（アーキテクチャごとのコードにだけある脆弱性を取りこぼさないため）。ランナーの中だけで使い、ホストにも `go.mod` にも入れない（外部モジュールを入れない方針は sigil 本体のコードの話で、CI の道具は当たらない）。対処は `.tool-versions` の Go の版を上げること（`go.mod` は下限なので、パッチの版は書かない）。脆弱性はコードを変えなくても後から公表されるので、定期実行でも動かす。govulncheck の版は Dependabot では拾えないので、手で上げる（四半期に 1 回を目安にする）。
- **Go の版**: `actions/setup-go` に `go-version-file: .tool-versions` を渡し、手元と同じ版にする。`GOTOOLCHAIN=local` にして、`go.mod` を理由に別の版のツールチェーンをダウンロードさせない。

### 守ること

- **`permissions: contents: read`** をワークフローの先頭に書き、書き込み権限を渡さない。
- `actions/checkout` は `persist-credentials: false` にする（後の手順にトークンを残さない）。
- どのジョブにも `timeout-minutes: 15` を付ける（テストが FIFO や git の入力待ちで止まったときに、既定の 360 分までランナーを使い続けないため）。
- 使う Actions は `actions/checkout`、`actions/setup-go`、`codecov/codecov-action` に限る。別のリポジトリの再利用ワークフローとコンテナイメージは使わない（ロックファイルで固定されないため）。

### Actions の固定（gh-actions-lock）

GitHub 公式の gh の拡張 `github/gh-actions-lock` で、ワークフローが使う Actions を、間接的に使うもの（composite action の中など）も含めて、正確なコミットに固定する。固定した結果は `.github/workflows/actions.lock` に記録し、コミットする。

- **ロックファイルは手元（ホスト）で作る**。ワークフローを足したときと、`uses:` を変えたときに `gh actions-lock` を実行する。コミットの前に `gh actions-lock --verify-local`（オフラインで、すべての `uses:` がロックファイルにあるかを見る）を通す。拡張はホストに版を固定して入れる（`gh extension install github/gh-actions-lock --pin <版>`）。
- ロックファイルに載ったワークフローは、YAML のタグではなく、ロックされたコミットで動く（docs.github.com「Workflow dependency lockfiles」）。そのため YAML の `uses:` は読みやすいタグ（`v7.0.1` など）のまま書く。
- **CI では拡張を入れない**（`--verify` のワークフローを作らない）。実行を止めるのは、ジョブの開始時のランナー側の確認で、CI の `--verify` は、それより先に分かりやすく落とすだけの補助になるため。
- ロックファイルに載っていないワークフローの実行は、リポジトリのポリシー「Require lockfile」（Settings → Actions → Policies）で止める。個人のアカウントの公開リポジトリで使えるかは、ドキュメントに書かれていないので、設定画面で確かめる。使えず、ロックされたコミットで動くことも確かめられなければ、YAML の `uses:` もコミットの SHA で固定する（`actions/checkout@<40 文字の SHA> # v7.0.1`）。
- **ロックファイルの差分は必ず読む**。`v4` のような動くタグが古いコミットに戻されても検出されない（gh-actions-lock の Limitations）。`--accept-moved` は使わない。
- 更新は Dependabot（`github-actions` だけ）に PR を作らせる。`cooldown`（`default-days: 7`）で、出てから 7 日たった版だけを提案させる。Dependabot は、ロックファイルに載ったワークフローのエントリも更新する（ドキュメントによる）。取り込む前にロックファイルの差分を読む。更新されていなければ、その PR のブランチで、ホストで `gh actions-lock --relock` を実行する。

### GitHub 側の設定（利用者が行う）

- Codecov にリポジトリを登録し、`CODECOV_TOKEN` を Secrets に入れる。
- main ブランチの保護で、ci.yml と vulncheck.yml のジョブの成功をマージの条件にする。
- Settings → Actions → Policies で「Require lockfile」のポリシーを作り、Active にする（使えるかを確かめる）。

## 19. キーチェーン（issue #25）

- 状態: 承認済み（2026-11-24）・実装済み

### 目的

シークレットを 1Password（`op run`、7 章）からしか注入できない。1Password を使えない端末でも、macOS のキーチェーンから同じように注入できるようにする。使い方の流れ（`.sigil` への列挙、承認の画面、コンテナへ `-e NAME` で渡す）は 1Password と同じにし、違うのは `.env` / `secrets.env` に書く参照だけにする。

対象は、GUI でログインしている Mac で sigil を使う場合。SSH で入ったときなど、解錠のダイアログを出せない場合は、エラーで止まればよい（止まったままにならないこと）。

### やらないこと

- Bitwarden などほかの提供元。`bw` には `op run` に当たる仕組みがなく、セッショントークンの扱いが要る。Secrets Manager の `bws run` は別の製品。必要になったら別の issue にする。
- 全体設定の 1 行で、端末ごとに提供元を切り替える仕組み（下の「考えた方法」の B）。
- ログインキーチェーンなど、専用のキーチェーン以外を読むこと。
- キーチェーンや項目を sigil が作る・書き換える・ロックすること（登録は利用者が `security` で行い、README で案内する。ロックは利用者が設定した自動ロックに任せる）。
- プロジェクトごとに読める項目を制限する仕組み（下の「受け入れるリスク」）。
- キーチェーンのパスを環境変数で上書きする仕組み（作らないので、`config.deniedEnvs` に足すものもない）。

### やってはいけないこと

- リポジトリが書ける `.env` によって、専用のキーチェーン以外の項目（ログインキーチェーンの gh のトークンなど）が読まれる。
- 値やキーチェーンのパスワードが、コマンドライン引数・ログ・エラーメッセージに出る。
- `.env` や `.sigil` によって、sigil が実行する `security` 以外のコマンドや、`security` の別の動作（項目の書き換え・削除・書き出し）を起こせる。
- キーチェーンから読むはずだった名前に、別の値（ホストのシェルの同じ名前の値、`keychain://...` という文字列）が入ってコンテナに渡る。
- `.sigil` がなくても、キーチェーンの参照だけで承認を飛ばせる。

### 考えた方法

| | 方法 | 採否 |
|---|---|---|
| A | 参照のスキームで提供元を分ける（`op://...` / `keychain://...`）。全体設定には、読む専用キーチェーンだけを書く | **採用** |
| B | 参照を提供元によらない形（`secret://openai`）にし、全体設定で端末の提供元を選ぶ | 見送り。1Password の vault / item / field とキーチェーンの項目名を対応づける仕組みが要り、大きくなる。`.env` と `secrets.env` はどちらも端末ごとのファイルなので、A でも端末ごとの使い分けはできる |
| C | 値を取り出すコマンドを設定に書ける汎用の提供元 | 見送り。プロジェクトの `.sigil` から書けると、ホストで任意のコマンドを実行される。全体設定だけに限っても、今回の目的には大きすぎる |

### 1Password との違い（前提の変化）

1Password では `op run` が値を取りに行き、起動し直した sigil は環境変数として受け取るだけだった。キーチェーンには `op run` に当たる仕組みがなく、cgo を使わないので Security.framework も呼べない。そこで **sigil が `/usr/bin/security` を実行し、その標準出力から値を受け取る**。値がメモリに載ること自体は 1Password でも同じ（起動し直した sigil の環境変数にある）。変わるのは、sigil が自分で外部コマンドを実行して値を読みに行く点で、この章の制限で守る。

### 書き方

`.env`（プロジェクト）と `secrets.env`（全体）:

```sh
OPENAI_API_KEY=op://Dev/OpenAI/credential
WAKATIME_API_KEY=keychain://wakatime
```

- 形は `keychain://<service>`。account は書かない（専用のキーチェーンなので、service だけで足りる。同じ service の項目を複数作らないよう README で案内する）。
- `<service>` は `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`。`-` で始まるもの（`security` のオプションとして読まれる）、`/`、空白、引用符などは、行番号付きのエラーで終了する。
- 行末のコメント（`KEY=keychain://x  # ...`）は扱わない（今の `.env` の読み方と同じ。コメントは行頭の `#` だけ）。書けば service の検査でエラーになる。
- 1 つのファイルに `op://` と `keychain://` を混ぜて書ける。
- どちらでもない値の行は、今までどおりアプリの設定として sigil は扱わない（7 章）。

全体設定（`~/.config/sigil/config`）:

```
keychain ~/Library/Keychains/<名前>.keychain-db
```

- **全体設定でだけ書ける**。プロジェクトの `.sigil` に書けば、行番号付きのエラーで終了する（リポジトリに探す先を変えられないように）。
- 2 回以上書けばエラー。
- 値は絶対パスか、`~/` で始まるパス。`~/` は、sigil がプロジェクトの特定に使うのと同じホーム（`UserHomeDir`）に展開する。`~` だけ、`~user/`、相対パスはエラー。2 語の書式なので、空白を含むパスは書けない（README に書く）。
- ファイルの存在と置き場所は、設定を読むときではなく、キーチェーンの参照を読む直前に確かめる（キーチェーンを使わないプロジェクトで止めないため）。

### キーチェーンのパスの確かめ方

`security` を呼ぶ直前に、次をすべて確かめる。どれかに当てはまらなければ、エラーで終了してコンテナを作らない。

- `filepath.EvalSymlinks` でリンクを解いたパスが、`<ホーム（リンクを解いたもの）>/Library/Keychains/` の**直下**にある。専用のキーチェーンをプロジェクトの中や dotfiles の下など、コンテナにマウントされうる場所に置かれると、コンテナがファイルを持ち出してオフラインで総当たりしたり、差し替えて解錠のパスワードを入力させたりできるため。
- ログインキーチェーンを指していない。ファイル名を小文字にして `login` で始まるもの（`Login.keychain-db` や、パスワードを変えたあとに残る `login_renamed_1.keychain-db` を含む）を拒否する（APFS は大文字小文字を区別しないため）。あわせて、`~/Library/Keychains/login.keychain-db` / `login.keychain` と同じファイル（`os.SameFile`。ハードリンクなど）も拒否する。ログインキーチェーンのファイルがないときは、比べる相手がないだけなので拒否の理由にしない。
- ファイルが存在する。`security` に存在しないパスを渡したときに検索リスト（ログインキーチェーン）へ落ちるかは、実機の検証（下の手順 5）で決着がつかなかったので、sigil は `security` を呼ぶ前に必ず存在を確かめる。
- 通常のファイルで、持ち主が sigil を実行しているユーザーである。
- `security` には、**リンクを解いたパス**を渡す（確かめたものと使うものを同じにする）。
- `security` は、`/` を含まない名前を `~/Library/Keychains/` からの相対名として解決するが、sigil は必ず絶対パスを渡すので、その解決は起きない。

### 名前と参照の組の選び方

7 章の選び方を、キーチェーンの参照にも同じように使う。

- プロジェクトの `.env`: 値が `op://` か `keychain://` で、設定で列挙された名前で、拒否する名前ではない行だけを選ぶ。それ以外は注意を出して使わない。
- 全体の `secrets.env`: 拒否する名前があればエラー（今までどおり）。参照ではない値（生の値）の行もエラー（下の「全体の secrets.env の生の値」）。キーチェーンの参照は、設定で列挙された名前のものだけを読む（使わない項目のために解錠を求めないため）。

### 全体の secrets.env の生の値（issue #27）

`secrets.env` に書けるのは `op://` と `keychain://` の参照だけにする。参照ではない値（`X=abc`、`X=`、`X="abc"`）の行があれば、`<パス>:<行番号>: X の値が参照ではありません…` のエラーで終了し、コンテナを作らない。エラーには名前と行番号だけを出し、値は出さない。名前を `env` で列挙しているかどうかにかかわらず、ファイル全体に当てはめる。

- 生の値が sigil の環境に入るのは、op run に `secrets.env` を渡したとき（`op://` が 1 つ以上あり、`op` がある端末）だけ。それ以外の端末では、sigil は `LookupEnv` を見るので、ホストのシェルの同じ名前の値が代わりに渡っていた（シェルになければ渡らない）。同じファイルで端末ごとに渡るものが変わり、利用者の意図と違う（権限の広い）トークンが渡りうる。
- sigil が生の値を読んで `SecretEnv` で渡す案は採らない。ホストのファイルの値を sigil が持つことになり、op run と同じ解釈（引用符など）で読む必要が出るため。README と `examples/` は、もともと `secrets.env` を参照を書くファイルとして案内している。秘密ではない値を全体で渡したいときは、ホストのシェルに置いて `env X` と列挙すればよい。
- プロジェクトの `.env` は今までどおり（アプリの設定の行を書ける。7 章）。

### 同じ名前が複数にあるとき

**全体の `secrets.env` を優先する**（7 章の op run の順序と同じ。プロジェクトの `.env` で全体のシークレットを上書きされないように）。全体の `secrets.env` の行は、`op://`・`keychain://` のどちらでも、プロジェクトの `.env` の参照に勝つ（生の値はエラー。上の「全体の secrets.env の生の値」）。名前ごとに勝つものを先に決め、その提供元から読む。

| 全体 `secrets.env` | プロジェクト `.env` | 使うもの |
|---|---|---|
| `op://` | `keychain://` | 全体の 1Password。キーチェーンは読まない |
| `keychain://` | `op://` | 全体のキーチェーン |
| なし | `keychain://` | プロジェクトのキーチェーン |

- プロジェクトの分の op run の env ファイル（7 章）には、勝ったものが `op://` の組だけを入れる。
- 全体の `secrets.env` は今までどおりそのまま op run に渡す。`keychain://` の行は op run が文字列のまま環境変数にするが、そのあとでキーチェーンの値で置き換えるか、置き換えられなければ渡さない（下の「渡すかどうか」）。
- 全体の `secrets.env` の `op://` の値が環境に入るのは、op run で起動し直し、そのとき `secrets.env` を op run に渡した（`op://` を含む）ときだけ。`op` がない端末では読み込まれない。そのとき、全体の `op://` の名前（全体に負けたプロジェクトの名前を含む）は渡さない（下の「渡すかどうか」）。

### 読み出し

```
/usr/bin/security find-generic-password -s <service> -w <リンクを解いた専用キーチェーンのパス>
```

- **絶対パスで実行する**（`LookPath` を使わない。PATH の乗っ取りを避けるため）。
- 引数は別々の argv として渡し、シェルを通さない。
- 項目ごとに 1 回実行する。
- 子プロセスの扱い:
  - 環境は最小にする。少なくとも sigil 自身の環境（inner では 1Password のシークレットが入っている）は引き継がない。実機で確かめたところ、`security` は空の環境でも動いたので、環境は空にする。
  - 作業フォルダは `/`、標準入力は `/dev/null`。
  - `SysProcAttr{Setsid: true}` で制御端末から切り離す（`security` が `/dev/tty` に直接パスワードを求めたり、演出とぶつかったりしないように）。
  - タイムアウトは 120 秒。過ぎたら止めて、エラーで終了する（解錠のダイアログに誰も応えないときに、止まったままにならないように）。
- 標準出力は 64KiB まで読む。超えたら、切り詰めずにエラーにする。末尾の改行を 1 つだけ取り除いたものを値とする。値に NUL があればエラー（環境変数に入れられないため）。
- 標準エラーはそのまま表示しない。制御文字・書式文字を取り除き、改行を空白にまとめて 1 行にし、短く切ってから表示する。終了コードは出してよい。標準出力（値）は、エラーにも `%v` にも含めない。
- 項目がない、キーチェーンのパスの確かめでだめだった、`security` が失敗した・時間切れのときは、エラーで終了してコンテナを作らない（`op run` も参照を解決できなければ止まるので、それにそろえる）。
- 全体設定に `keychain` がないのに、読むべきキーチェーンの参照があるときは、注意を出して続行する。その名前は**渡さない**（下の「渡すかどうか」）。

### 渡すかどうか

今は、設定で列挙された名前を、sigil 自身の環境にあるかどうか（`LookupEnv`）で絞って `-e NAME` にしている（8 章）。キーチェーンの値は sigil 自身の環境には入れないので、次のように判断する。

- 勝ったものが `keychain://` の名前は、**読めた値があるときだけ**渡す。読めなかった（`keychain` の設定がない）ときは、ホストのシェルに同じ名前があっても、inner の環境に `keychain://...` の文字列があっても渡さない。利用者がキーチェーンに置いた権限の狭いトークンの代わりに、シェルの権限の広いトークンが渡ることがないように。
- 全体の `secrets.env` に `op://` で書いた名前（プロジェクトの `.env` の参照が負けた名前も、全体にだけある名前も）は、**全体の値を読み込めたとき**（op run から起動し直した側で、`secrets.env` を op run に渡したとき）だけ `LookupEnv` で判断する。読み込めなかったときは、「注意: X は全体の secrets.env から読み込むはずでしたが、読み込めなかったので渡しません」と出して渡さない。`LookupEnv` を見ると、全体の値ではなくホストのシェルの値が渡ってしまうため（全体が `keychain://` のときは、上のキーチェーンの扱いになる。issue #27 で、全体にだけある名前にも広げた）。
- それ以外の名前は、今までどおり `LookupEnv` で判断する。
- WakaTime の判定（`WAKATIME_API_KEY` を渡すか）も、同じ判断の結果を使う。
- 読んだ値は、`docker run` を実行するコマンドの環境に、sigil 自身の環境（`Environ()`）の**後ろに** `NAME=値` として足す（Go の `exec` は、同じ名前が複数あると後のものを使う）。`docker run` の引数は今までどおり `-e NAME` だけ。sigil の環境（`os.Setenv`）は変えない。

### 順序

```
設定を読む → 承認（6 章） → [op:// があれば op run で起動し直す（7 章）] → キーチェーンから読む → docker run
```

- 承認の画面のあとで読む。解錠を求める前に、何を渡すかを見せるため（7 章と同じ考え方）。承認で `n` なら `security` を呼ばない。
- op run で起動し直したときは、起動し直した側（inner）で読む。
- 読むのは、承認のハッシュを計算したのと同じ読み込みの内容から選んだ組。読み直さない。`SIGIL_INNER` を外から設定され、op run を経ていないときも同じ。
- 既存のコンテナに入るときは、読まない（9 章。作成時の値が使われる）。

### ロックされているとき

専用のキーチェーンは、自動ロック（`security set-keychain-settings -l -u -t <秒>`）を設定して使う前提にする（README で案内する）。sigil は読み終えたあとにロックし直さない（利用者の判断。自動ロックの時間内に別のプロジェクトのコンテナを作るときは、パスワードを聞かれない）。

実機で確かめたところ、ロックされているときの `security find-generic-password` は macOS の解錠ダイアログを出し、パスワードを入れると値を返した。

- ダイアログにそのまま任せる（タイムアウトは上のとおり）。ダイアログを待つあいだは演出を描かない（17 章の刻印と同じ考え方）。
- エラーになったとき（SSH など、ダイアログを出せないときを含む）は、「`security unlock-keychain <パス>` を実行してください」と知らせて終了する。sigil がパスワードを受け取ったり、`-p` で渡したりはしない。

### 承認の対象と画面

- **承認の対象があるか**の判定に、キーチェーンの組を含める。今の `approve()` は「`.sigil` も 1Password の組もない」ときに確認を飛ばすので、`.sigil` がなく、`.env` に全体設定で列挙された名前のキーチェーンの参照しかないリポジトリでも、必ず確認を出す。
- 承認のハッシュ（6 章）は、**優先順位を決める前の**プロジェクトの組（1Password とキーチェーンの両方）から作る。`.env` に出た順に、`NAME="op://..."` / `NAME="keychain://<service>"` の行にする。op run に渡す env ファイル（勝ったものだけ）とは別に作る。
  - こうすると、1Password の組だけのときは今の `RenderEnv` と同じバイト列になり、既存の承認記録はそのまま使える。全体の `secrets.env` を編集しただけで、プロジェクトの承認が変わることもない。
- 全体設定の `keychain` のパスはハッシュに入れない（ホストのファイル。6 章の全体設定と同じ扱い）。
- 確認の画面では、組ごとに提供元を分けて表示する（例: `1Password  op://Dev/OpenAI/credential` / `キーチェーン  keychain://wakatime`）。全体の `secrets.env` に負けて使われない組は、そのことが分かるように添える（例: 「全体の設定が優先されるため使わない」）。文言と見た目は 16 章の決まりに従い、builder が決める。
- 作成時の段階「禁書庫から召喚する」の Note は、使った提供元にする（`1Password` / `キーチェーン` / `1Password・キーチェーン`）。

### 受け入れるリスク

- **専用キーチェーンの項目は、承認さえ通れば、どのプロジェクトの `.env` からも読める**。1Password の vault と同じ性質で、守るのは承認の画面（参照先の service 名を必ず表示する）。プロジェクトごとに読める service を全体設定で許可する仕組みは、必要になったら別の issue にする。
- **解錠中は、ホストで動くほかのプロセスも確認なしで読める**（`-T` を付けずに作った項目は `/usr/bin/security` が信頼済みになるため）。コンテナの中のコードからは届かないので、sigil の守る範囲（1 章）の外。項目のアクセス制御（`-T ""` で毎回確認させる）を README の既定にするかは、実機の結果で決める。
- **値は `docker inspect` で見える形でコンテナの設定に残る**。1Password と同じ。キーチェーンで値を替えても既存のコンテナには反映されないので、README に「値を替えたら `sigil stop` して作り直す」と書く。

### 構成

- `internal/opwrap` を、スキームで参照を分ける形に広げる（例: `internal/secret`。名前は builder が決める）。参照の検証はスキームごとに行う。
- `security` の実行は `app.Deps` の関数フィールドにし、テストでは偽物を使う（実物のキーチェーンに触れない）。キーチェーンのパスの確かめ（リンクの解決、持ち主）も差し替えられるようにする。
- 段階を分ける: 1) スキームで分けるだけのリファクタ（挙動は変えない） 2) キーチェーン対応。

### テスト（13 章に足す）

- 参照の解析: `keychain://` の正常系、`-` で始まる・`/` や空白や制御文字を含む service、行末のコメントを拒否する
- 全体設定の `keychain`: `.sigil` に書けばエラー、2 回書けばエラー、相対パス・`~`・`~user/` はエラー、`~/` の展開
- キーチェーンのパス: `~/Library/Keychains/` の直下でない（リンクを解いた先で判断）、`login.keychain-db`、通常のファイルでない、持ち主が違う → `security` を呼ばない。`security` に渡すのはリンクを解いたパス
- `security` の argv が `find-generic-password -s <service> -w <パス>` で、実行するのが `/usr/bin/security` である。子プロセスの環境に sigil の環境（1Password のシークレットを模した値）が入らない
- 出力が 64KiB を超える・NUL を含む → エラー。時間切れ → エラー
- 読んだ値が `docker run` の引数に現れず、docker のコマンドの環境にだけある。ホストに同じ名前があってもキーチェーンの値が使われる
- `keychain` の設定がない → 注意を出し、その名前は、ホストに同じ名前があっても、inner の環境に `keychain://...` があっても渡さない
- WakaTime の判定がキーチェーンの値で正しく働く
- 同じ名前の優先順位（上の表の 3 通り）
- 全体の `op://` の名前（負けたプロジェクトの名前と、全体にだけある名前）は、全体の値を読み込めないとき（`op` がない）、ホストに同じ名前があっても渡さず、注意を出す。`secrets.env` を op run に渡した inner では渡す
- 全体の `secrets.env` に生の値の行があれば、行番号と名前を付けたエラーで止まり、値はエラーに出ない。docker・op・`security` を呼ばない
- 承認: `.sigil` なし・キーチェーンの組だけで確認が出る。`n` → `security` も docker も呼ばない。キーチェーンの組の追加・差し替えで聞き直す。1Password の組だけのときのハッシュが今の `RenderEnv` と同じバイト列。全体の `secrets.env` だけを変えてもハッシュは変わらない
- op run から起動し直した側でキーチェーンを読み、起動し直す前の側では読まない
- 項目がない・`security` が失敗 → docker を呼ばない。エラーに値も標準エラーの制御文字も出ない

### 実機での検証（14 章に足す）

テスト用のキーチェーンを作って使う。利用者のキーチェーン（ログインキーチェーンや、利用者が作った専用キーチェーン）は開かない・読まない。テスト用のキーチェーンの作成・項目の追加・ロック・削除は、Claude が `security` で行ってよい（利用者の判断）。解錠のダイアログや承認の画面は、利用者に cmux のペインで見てもらう。

1. `security list-keychains` の結果を控える。
2. `~/Library/Keychains/sigil-dev-test-<ランダム>.keychain-db` に、テスト用のパスワードでキーチェーンを作り、テスト用の値の項目を足す（テスト用の値なので、引数に載せてよい）。置き場所の制限があるので、一時フォルダではなくここに作る。
3. テスト用の全体設定（`XDG_CONFIG_HOME` を一時フォルダに向ける）に `keychain <テスト用キーチェーン>` を書き、`SIGIL_IMAGE=sigil:dev-test` のテスト用プロジェクトの `.env` に `keychain://` の参照を書いて、コンテナの中で値が見えることを確かめる。
4. キーチェーンをロックしてから作り直し、ロックされているときの挙動を確かめて、上の「ロックされているとき」を決める。
5. 存在しないパス（`~/Library/Keychains/` の直下の、ないファイル）を指したとき、sigil がその前に止まることを確かめる。あわせて、`security` に存在しないパスを直接渡したときに、検索リスト（ログインキーチェーン）に落ちないかも確かめて記録する（テスト用の項目名で調べ、利用者の項目は読まない）。
   - 結果: sigil は `security` を呼ぶ前に止まった。`security` に存在しないパスを直接渡すと、項目がないときと同じ終了コード 44 になり、検索リストに落ちたのかどうかは見分けられなかった（決着がつかなかった）。そのため、sigil が `security` の前に存在を確かめる（上の「キーチェーンのパスの確かめ方」）。
6. 項目のアクセス制御（`add-generic-password -T ""`）で毎回確認が出るかを確かめ、README の案内に反映する。
7. `security -w` が、表示できない文字を含む値をどう出すか（16 進になるか）を確かめ、README に書く。
8. 後片付け: テスト用のキーチェーンを `security delete-keychain` で消し、`security list-keychains` が 1. と同じに戻ったことを確かめる。

### README

- 専用のキーチェーンの作り方（`security create-keychain ~/Library/Keychains/<名前>.keychain-db`。パスワードは引数に書かず、入力を求めさせる）。`~/Library/Keychains/` の直下に置く必要があること。検索リストに加わるかは、`security list-keychains` で確かめるよう案内する（Apple の man ページでは `create-keychain` は検索リストに加えるとあるが、検証した 1 台の Mac では変わらなかった）
- 同じ名前を 1 つの `.env` に 2 回書かない（`op://` と `keychain://` を両方書くと、どちらも承認の対象になるが、実行時は順序によらずキーチェーンの値が使われる。`keychain://` を 2 回書くと両方読み、後のものが使われる）
- 自動ロックの設定（`security set-keychain-settings -l -u -t <秒> <パス>`）
- 項目の足し方（`security -i` の対話モードの中で `add-generic-password -s <service> -a sigil -w <値> <絶対パス>` と打つ。シェルで `-w 値` と打つと `ps` と履歴に残り、`-w` のあとにパスを続けるとパスが値として読まれて既定のキーチェーンに入るため）。同じ service の項目を複数作らない。値は印字できる文字の 1 行にする。対話モードで打った値は画面に表示され、スクロールバックやペインのログに残ること、空白や引用符を含む値は引用符で囲むこと。読むたびに確認させたいときは `-T ""` を付ける
- 全体設定の `keychain` と、`.env` の `keychain://` の書き方（行末にコメントを書かない、パスに空白を使えない）
- 「常に許可」を選ぶと、同じユーザーのほかのプロセスも `security` 経由で読めるようになること
- 値を替えたら `sigil stop` して作り直すこと

## 20. 読み取り専用のマウント（issue #2）

### 目的

完全に別のリポジトリ（ライブラリのソースなど）を、調査や参照のためにコンテナから読めるようにする。
親フォルダ（`~/src` など）で実行して両方を見ることはできない（5 章。中に別のリポジトリがある、git ではないフォルダは拒否する）。

### やらないこと

- 書き込めるマウント。必要になったら `rw` という別の指定として足す（`ro` の意味は変えない）。
- コンテナ内のパスの指定（`ro <host>:<container>`）。`/workspace/<名前>` に固定する。
- 全体設定での `ro`。全体設定に書くと、すべてのプロジェクト（信頼できないものを含む）のコードからそのフォルダが読めるため。
- マウントしたフォルダの中の `.env` などを隠すこと（「受け入れるリスク」を参照）。

### 書き方

プロジェクトの `.sigil` に、1 行に 1 つ書く。

```
ro ~/src/some-library      # /workspace/some-library に読み取り専用でマウント
ro /opt/src/other-repo     # /workspace/other-repo
```

マウントしてよい範囲は、全体設定（ホストのファイル）に `ro_root` で書く。`ro` は、どれかの `ro_root` の中（`ro_root` そのものを含む）でなければエラーになる。`ro_root` がひとつもなければ、`ro` はすべてエラー（「全体設定に ro_root を書いてください」と案内する）。

```
# ~/.config/sigil/config
ro_root ~/src
ro_root /opt/src
```

- `.sigil` はリポジトリの中にあり、信頼できない。拒否する場所の一覧（`CheckSafe`）だけでは、`~/.kube`、`~/.claude`、`~/.local`（sigil 本体と承認記録）、`~/Documents` にある別のプロジェクトの `.env` などを防ぎきれない。マウントしてよい範囲は、1Password と同じく、ホストの信頼できる側で決める。
- `ro_root` は全体設定でだけ書ける。`.sigil` に書けばエラー。
- `ro_root` も `~/` か `/` で始め、シンボリックリンクを解決し、`CheckSafe` を通す（`ro_root ~` などは拒否する）。存在しない `ro_root` は飛ばす（外付けのディスクが外れているときなどに、ほかの `ro_root` の中の `ro` まで止めないため。許す範囲が狭まるだけ）。`ro` がどの `ro_root` にも入らなければ、飛ばした `ro_root` も添えてエラーにする。
- パスに空白は書けない（1 行は 2 語。6 章）。

### パスの確かめ方

コンテナを**新しく作るたび**に、承認より前に、次の順で確かめる。どれかに当てはまれば、docker を呼ばずにエラーで終了する（エラーは `<.sigil のフルパス>:<行番号>: <内容>`）。

1. `~/` か `/` で始まる（`config.ExpandHome`）。相対パス、`~`、`~user/` は拒否。
2. `..` の要素を含まない（展開したあと、`/` で区切った要素で判定する）。
3. 表示されない文字（`unicode.IsPrint` が偽のもの）と、ASCII 以外の空白（全角空白 U+3000、NBSP など）と、空白に見える文字（U+115F、U+1160、U+2800、U+3164、U+FFA0）を含まない。展開したパスと、解決したパスの両方で確かめる（承認の画面を偽装させないため。7 章の参照と同じ考え方。ASCII 以外の空白は、画面で普通の空白と見分けられない）。
4. シンボリックリンクを、`filepath.EvalSymlinks` ではなく、解決済みの `ro_root` から 1 段ずつたどって解決する（`walkResolve`）。書かれたパスが文字列としてどの `ro_root`（解決したものか、書かれたもの）の中にもなければ、何にも触れずに拒否する。たどる途中では、(a) 次に触れるパスが `ro_root` の外なら（リンクの先が外を指すなど）触れずに拒否し、(b) プロジェクトの中（`within` によるファイルの同一性で判定）にあるシンボリックリンクはたどらずに拒否し、(c) 絶対パスの先に `..` があれば拒否し、(d) 40 個を超えるリンクは循環として拒否する。`.sigil` は承認より前に読むので、`/net/<ホスト>/...`（macOS の autofs）へのリンクを、プロジェクトやほかのリポジトリ（別のプロジェクトのコンテナが書ける）に置くだけで、承認より前に外部へ接続させたり、パスの有無を探らせたりできてしまうため。存在しなければエラー。
5. 解決した先がフォルダである。
6. 解決したパスが、解決したどれかの `ro_root` の中にある。比較はファイルの同一性で行う（`CheckSafe` と同じ `within`）。
7. 解決したパスが、プロジェクトと同じ判定（`project.CheckSafe`。全体設定と状態のフォルダも守る）を通る。`ro_root` の中でも、秘密情報を含む場所は拒否する。守る場所がシンボリックリンク（例: `~/.config -> ~/src/dotfiles/config`）なら、その実体の場所も守る。
8. 解決したパスに `:` を含まない（`-v` の区切りと衝突するため）。
9. 解決したパスが、プロジェクトそのものか、その中ではない（すでにマウントされているので意味がない。コンテナが書き換えられる場所を ro の元にしないため）。
10. マウント先の `<名前>` が空・`.`・`..` ではなく、`/workspace/<名前>` が、プロジェクトのコンテナ内パスや、ほかの `ro` のマウント先と一致しない（どちらも `SafeName` の置き換えをしたあとの文字列で比べる）。

マウント先の `<名前>` は、**書かれたパス**（展開・`filepath.Clean` したもの）の最後の要素にする。シンボリックリンクの先の名前ではなく、利用者が書いた名前で見分けられるようにするため。`:` か `,` を含む名前は、プロジェクトと同じく `SafeName` にする。

docker には、書かれたパスではなく**解決したパス**を渡す。途中のシンボリックリンクを docker にたどらせないため。

**`docker run` の直前に、もう一度確かめる。** 承認から `docker run` までには、op run での起動し直しや、キーチェーンの解錠のダイアログが入り、長く空くことがある。その間に、解決したパスの途中のフォルダを差し替えられないよう（たとえば、別のプロジェクトのコンテナが書き込めるフォルダの中を `ro` に書いた場合）、直前に同じ手順で解決し直し、承認したもの（解決したパスとマウント先）と一致しなければエラーにする。

### 承認

- 対象に、`.sigil` の内容に加えて、`ro` ごとの「解決したホスト側のパスとマウント先」を含める。`.sigil` の文字列だけを対象にすると、承認のあとにシンボリックリンクの向きを変えるだけで、別のフォルダがマウントされるため。
- ハッシュ: `ro` があるときだけ、6 章の内容の後ろに `"\0ro\0"` と、`ro` ごとに `<解決したパス>\0<マウント先>\0` を足す。`ro` がなければ今までと同じバイト列なので、既存の承認記録はそのまま使える。
- 区切りの NUL が紛れないよう、`.sigil` に NUL があればエラーにする（パスと名前の NUL は、手順 3 の表示されない文字として拒否される。`.env` から作る部分は `NAME="op://..."` の行だけで NUL を含まない）。
- op run から起動し直された側（`SIGIL_INNER`）でも、確かめ直して照合する（6 章と同じ）。
- 画面: 区分「写本（読み取り専用のフォルダ）」に、`<解決したパス> → <マウント先>` を並べる。区分の下に「中の .env なども、コンテナから読めます」と添える。Plain の文面は golden テストで固定する。

### docker

```
-v <解決したパス>:/workspace/<名前>:ro
```

`.git` の `-v` のあと、Neovim の設定の前後のどちらでもよい。`.sigil` に書かれた順に付ける。

マウントしたリポジトリでは、`safe.directory` を足さなくても、コンテナ内の git（`git log` / `git status`）が動く（実機で確かめた。イメージの利用者の UID をホストに合わせているため、所有者が同じに見える）。

### 既存のコンテナ

作成時のマウントがそのまま使われる（9 章）。`ro` を変えたら `sigil stop` してから作り直す。layout の版は変えない（`ro` がないコンテナの配置は変わらないため）。

**停止中のコンテナを起動する前に、確かめ直す。** docker は `docker start` のたびにマウント元のパスを解決し直す。既存のコンテナに入るときは設定の読み込みも承認もしない（9 章）ので、そのままでは、作成のあと（Mac の再起動まで、など長い間）に途中のフォルダをシンボリックリンクに差し替えられると、次の起動で別のフォルダがマウントされる。

- 作成時に、承認したマウント（解決したパスとマウント先）を JSON にして、ラベル `sigil.ro` に残す。`ro` がなくても `[]` を付ける（イメージが `sigil.ro` を持っていても、その値を受け継がないため。docker run のラベルはイメージのラベルより優先される）。ラベルはコンテナの中からは書き換えられない。
- ラベルの値は、イメージから受け継いだものかもしれないので、信頼できない値として扱う。形（絶対パス、`Clean` 済み、`/workspace/` で始まる、表示されない文字がない）を確かめ、エラーには `%q` で出す。
- 停止中のコンテナを起動する前に、`docker container inspect --format '{{json .Config.Labels}}'` でラベルを読み、記録したパス（解決済みで、シンボリックリンクを含まない）を先頭から 1 段ずつ `Lstat` する。途中にシンボリックリンクがあれば、その先には触れずに「変わった」とする（差し替えた先の `/net/<ホスト>` などに、承認なしで触れないため）。フォルダであれば起動する。
- 一致しなければ「写本が書き換えられました」、消えていれば「写本の在り処を確かめられません」として起動せず、`sigil stop` して作り直すよう案内する。ラベルを読めないときも起動しない。
- ラベルがなければ `ro` はない（`ro` はこの変更で入ったので、ラベルのない古いコンテナに `ro` のマウントはない）。
- 起動前の確かめでは `CheckSafe` もかけ直す（作成のあとで `~/.config` をそのフォルダにリンクした場合など）。`ro_root` は読み直さない（既存のコンテナでは設定を読まない。9 章）。`ro_root` を狭めたら、ほかの設定と同じく `sigil stop` してから作り直す。
- 実行中のコンテナは、マウントが済んでいるので確かめない（待ち時間を足さない）。

### 受け入れるリスク

- **マウントしたフォルダの中の秘密**: `.env`、`.env.local`、`apps/web/.env` などは、コンテナから読める。空のファイルを重ねる方法は、置き場所や名前のすべてを覆えず、守れている気にさせるので採らない。承認の画面で注意を出し、README にも書く。
- **直前の確かめから docker run / docker start までの差し替え**: 直前に確かめ直しても、docker が実際にマウントするまでの短い窓（ミリ秒）は残る。差し替えるには、その場所にホストで書き込める必要がある（例: 別のプロジェクトのコンテナ）。別の sigil のプロジェクトをすべて拒否すると、自分で sigil を使って開発しているライブラリを読むという主な用途ができなくなるので、拒否はしない（利用者の判断）。
- **承認のあとの中身の変化**: 承認するのはパスで、中身ではない。`ro` の先に後から `.env` や秘密のファイルが置かれても、聞き直さない。
- **`ro_root` の範囲**: `ro_root` の中は、どのプロジェクトの `.sigil` からでも（承認すれば）マウントできる。`ro_root` には、他人に見せてよいリポジトリの置き場だけを書く（README に書く）。
- **`.git`**: 読み取り専用なので、hooks や config は書き換えられない。コンテナ内の git が `ro` の先の `.git/config` の設定を実行しても、コンテナの中で動くだけ。sigil がホストの git を `ro` の先に対して呼ぶことはない。
- **マウント先の名前の正規化**: macOS は NFD と NFC を同じ名前として扱うが、マウント先はコンテナ（Linux）の中で、バイト列が違えば別のフォルダになる。衝突しても docker が別のフォルダとして作るだけで、ほかのマウントを覆わないので、正規化はしない（標準ライブラリに正規化がないこともある）。
- **画面の偽装**: パスと名前は、表示されない文字を拒否したうえで、エスケープして表示し、切り詰めずに折り返す（参照と同じ）。見た目の似た文字（ホモグリフ）は防がないが、表示するのは解決した実在のパスである。

### テスト（13 章に足す）

- 解析: `ro` の正常系、値がない・余分な値、全体設定に書くとエラー。`ro_root` の正常系、`.sigil` に書くとエラー。`.sigil` に NUL があるとエラー
- 拒否（docker を呼ばない）: `ro_root` がない、`ro_root` の外（`ro_root` の名前が前方一致するだけの別フォルダを含む）、`ro_root` の中を出ていくシンボリックリンク、相対パス、`~`、`..` を含む、表示されない文字、存在しない、フォルダではない、ホーム、`/`、`~/.ssh` の中、`~/.config` を含むフォルダ、大文字小文字だけ違うホーム、`~/.ssh` を指すシンボリックリンク、`:` を含む、プロジェクトの中、名前が `.` / `..`、マウント先の衝突（プロジェクト・ほかの `ro`）。`ro_root` そのものが危険な場所。`~/.config` が `ro_root` の中の dotfiles へのリンクのとき、dotfiles（と、それを含む `ro_root`）。存在しない `ro_root` は飛ばし、ほかの `ro_root` の中なら通す
- 承認: 写本の区分が画面に出る（Plain の golden）、シンボリックリンクの向きを変えると聞き直す、`ro` がなければハッシュが今までと同じ、inner（`ask` でない）でも確かめ直して照合する
- 直前の確かめ: 承認のあと `docker run` の前にシンボリックリンクの向きが変わると、コンテナを作らない
- 停止中のコンテナ: ラベルの通りなら起動する。途中のフォルダを差し替えた・消した・ラベルを読めないときは `docker start` しない。実行中ならラベルを読まない
- `docker run` のラベル: 必ず `sigil.ro` を付け（`ro` がなければ `[]`）、読み戻すと同じマウントになる。ラベルに表示されない文字があれば、記録が不正としてエラーにし、エラーに生で載せない
- `docker run` の引数: 解決したパスに `:ro` が付く、書かれた順

### 実機での検証（14 章に足す）

一時フォルダに、テスト用プロジェクトと、マウントされる側のリポジトリ（`.env` に偽の値を置く）を作る。全体設定は `XDG_CONFIG_HOME` を一時フォルダに向け、そこに `ro_root <一時フォルダ>` を書く（利用者の全体設定は変えない）。

1. `.sigil` に `ro <マウントされる側>` を書き、`sigil check` を実行する（承認は `/dev/tty` が必要なので、ユーザーに cmux のペインで実行してもらう）。写本の区分が画面に出て、`sigil check` がすべて ✓。
2. `sigil -- ls /workspace/<名前>` で読める。`sigil -- touch /workspace/<名前>/x` が失敗する。
3. `sigil -- git -C /workspace/<名前> log -1` が動くか（`safe.directory` の要否を決める）。
4. `ro ~/.ssh` と、`~/.ssh` を指すシンボリックリンクがエラーになり、コンテナが作られない。

### README

`.sigil` の書き方に `ro` を足し、マウントしたフォルダの中の `.env` などはコンテナから読めることを書く。

## 21. プロジェクトごとのボリューム（issue #7 フェーズ 1）

### 目的

あるプロジェクトのコード（依存パッケージ、ビルドスクリプト、テスト）が、ほかのプロジェクトのコンテナで実行されたり、ほかのプロジェクトのデータを読んだりできないようにする。sigil の目的はサプライチェーン攻撃からの防御なので、ふだん使うプロジェクトのどれか 1 つに悪意あるパッケージが混ざっても、ほかのプロジェクトに広がらないことを目指す。

これまで `sigil-cache`（`~/.cache`）・`sigil-go`（`~/go`）・`sigil-cargo`（`~/.cargo`）は全プロジェクトで共有していた。「ダウンロードのときにハッシュを検証するので共有してよい」としていたが、検証はキャッシュから**読むとき**には働かない。

| 共有していた場所 | 経路 |
|---|---|
| `~/go/bin`・`~/.cargo/bin`（PATH で `/usr/local/bin` より前） | `git` などと同じ名前の実行ファイルを置くと、ほかのプロジェクトで本物より先に実行される（旧 #15） |
| `~/.cache/go-build` | Go のビルドキャッシュは、読むときにサイズしか照合しない（Go 1.27.4 の `cmd/go/internal/cache`。ハッシュの照合は `GODEBUG=gocacheverify=1` のときだけ）。コンパイル済みのオブジェクトを差し替えると、ほかのプロジェクトのビルドに入る |
| `~/go/pkg/mod`、`~/.cargo/registry/src` | 展開済みのソースは、ビルドのたびには照合されない |
| `~/.cache/uv`、`~/.cache/npm/_npx` | `uvx` / `npx` は、キャッシュにある環境のコードをそのまま実行する（旧 #14） |
| `~/.cache` 全体 | 置かれたもの（ツールの履歴、ログなど）を、ほかのプロジェクトのコードが読める |

### やらないこと（issue #7 のあとのフェーズ）

- `sigil-claude`（`~/.claude`）、`sigil-nvim-data`、`sigil-nvim-state` は共有のまま残す。分けるにはログインやプラグインの扱いを変える必要があるので、フェーズ 2・3 で扱う（このあと、`sigil-claude` はフェーズ 2 で、`sigil-nvim-*` はフェーズ 3 で分けた。22・23 章）。それまでは、これらを通じた経路は残る。
- 信頼できないリポジトリ用の「隔離領域」（フェーズ 4）。
- フォルダを移したり消したりしたプロジェクトのボリュームを探して消すこと（ラベルを付けておくので、あとから足せる）。

### やってはいけないこと

- sigil が作っていない、または別のプロジェクトのボリュームを消す。
- 既存の共有ボリューム（`sigil-cache`・`sigil-go`・`sigil-cargo`）を消したり、プロジェクトごとのボリュームへ中身を移したりする（中身は信頼できないので、移すと汚染も移る）。
- `sigil stop` でボリュームを消す（間違えて実行しても、キャッシュやインストールしたものが消えないように）。

### 考えた方法

| 方法 | 結果 |
|---|---|
| 共有のまま、PATH の順序を変える | 採らない。イメージにない名前のコマンドや、キャッシュを通じた経路は防げない |
| `~/go/bin`・`~/.cargo/bin` だけを外す | 採らない。ビルドキャッシュ・uv・npx の経路が残る |
| **ボリュームをプロジェクトごとにする** | 採る。プロジェクトごとに 1 回目のダウンロードとビルドが要るが、ボリュームは `sigil stop` のあとも残るので、2 回目からは今と同じ |
| 名前だけで見分けて消す | 採らない。同じ名前の、sigil が作っていないボリュームを消しうる |
| **名前に加えてラベルで見分ける** | 採る（利用者の判断） |
| ラベルを `docker run --mount ...,volume-label=` で付ける | 採らない。`--mount` の値は CSV として解釈されるので、パスにカンマがあると、マウントの指定（`dst=` など）を差し込める |
| **`docker volume create --label` で先に作る** | 採る。値は argv の 1 要素として渡り、解釈されない |

### ボリューム

| 名前 | マウント先 |
|---|---|
| `<コンテナ名>-cache` | `/home/dev/.cache` |
| `<コンテナ名>-go` | `/home/dev/go` |
| `<コンテナ名>-cargo` | `/home/dev/.cargo` |

- コンテナ名（5 章）は `[A-Za-z0-9_.-]` だけなので、ボリューム名にもそのまま使える。
- ラベル: `sigil.project=<プロジェクトのホスト側パス>`（コンテナの `sigil.project` と同じ値）。

### 作るとき

`docker run` の直前（承認・`op run`・キーチェーンの読み取り・`ro` の確かめ直しのあと）に、ボリュームごとに次を行う。確かめてから `docker run` までのあいだに、別のペインの `sigil purge` がボリュームを消すと、`docker run -v` がラベルなしで作り直してしまうので、間を短くする。

1. あるかどうか: `docker volume ls --filter name=<名前> --format '{{.Name}}'` の出力の行に、`<名前>` と**完全に一致**する行があるか（`name=` の絞り込みは部分一致なので、Go の側で比べる）。コマンドが失敗したら、9 章と同じく「docker に接続できません」で終了する。`docker volume inspect` は、ないときも docker が使えないときも失敗するので、あるかどうかの判定には使わない。
2. なければ `docker volume create --label sigil.project=<パス> <名前>`。2 つのペインが同時に作っても、`docker volume create` は既にあれば何もせずに成功する。
3. ラベルを読む: `docker volume inspect --format '{{json .Labels}}' <名前>` を `encoding/json` で読み、`sigil.project` の値が `<パス>` と**バイトの完全一致**かを比べる（余白を取り除かない。末尾が空白・改行のパスと、それがないパスを同じものとみなさないため）。2 で作った場合も、作ったあとに読む。
4. 一致しなければ（ラベルがない場合を含む）、エラーで終了し、コンテナを作らない。sigil が作っていないボリュームや、別のプロジェクトのボリュームを、このプロジェクトのコンテナに渡さないため。
   ```
   sigil: 領域の残響が別のものと混ざっています
          ボリューム <名前> は、このプロジェクトのために sigil が作ったものではありません。中身を確かめてから docker volume rm で消してください
   ```
- docker が使えないなどで失敗したら、9 章と同じく終了する。
- 空のボリュームは、初回のマウントでイメージのフォルダの所有者を引き継ぐ（`docker volume create` で作った場合も同じ。実機で確かめる）。

### 既存のコンテナ

- `sigil.layout` を `3` に上げる。古いコンテナは 9 章のとおり、`sigil stop` してから作り直してもらう。
- 既存の共有ボリューム（`sigil-cache`・`sigil-go`・`sigil-cargo`）には触れない。README で、すべてのプロジェクトのコンテナを作り直したあとに `docker volume rm` で消してよいことを案内する。

### `sigil stop`

今までどおりコンテナだけを消す。消したあとに、`sigil purge` で消せるボリューム（名前とラベルの両方が合うもの）が残っていれば、そのことと消し方を知らせる。

```
sigil: 領域 <名前> を解除しました
sigil: 領域の残響は残しています。消すときは sigil purge
```

ボリュームが 1 つもなければ、2 行目は出さない。

### `sigil purge`

プロジェクトの中で実行する（4 章の「プロジェクトを特定してから動く」もの）。

1. 消す対象を集める。
   - コンテナ: `<コンテナ名>` があり（9 章の判定）、ラベル `sigil.project` が `<パス>` とバイトの完全一致のもの。一致しなければ一覧に入れず、消さずに警告する。
   - ボリューム: `<コンテナ名>-cache` / `-go` / `-cargo` の 3 つの名前それぞれについて、「作るとき」の 1 と 3 と同じ方法で、あるか・ラベルが `<パス>` と完全一致するかを確かめる。**名前の完全一致とラベルの完全一致の両方**が合うものだけを消す。名前の前方一致や `docker volume ls --filter label=` では選ばない（前方一致は、`foo` に対する `foo-1a2b3c4d-x` のような別のプロジェクトのボリュームにも合う。`--filter label=` は docker が値の余白を取り除くので、意図した値と違うもので選びうる）。ラベルの合わないものは、消さずに警告する。
2. どれもなければ「領域 <名前> に浄化するものはありません」と出して終了コード 0。
3. 消す対象を一覧で見せ、`/dev/tty` から 1 行読んで確かめる（承認の画面と同じ読み方。`y` / `yes` だけを承諾とする）。端末がなければ中止（終了コード 1）。`n` などなら何も消さない。
4. コンテナがあれば、ラベルが `<パス>` と完全一致することを確かめ直してから `docker rm -f`（`sigil stop` と同じ）。確認を待つあいだに別のコンテナに替わっていれば消さない。動いているコンテナは、ほかのペインのセッションごと終わるので、3 の一覧で「実行中のコンテナを止めます」と知らせる。
5. 消す直前に、各ボリュームのラベルをもう一度確かめ（確認を待つあいだに作り直されていないか）、`docker volume rm <名前>...`。**`-f` は付けない**（ほかのペインがコンテナを作り直して使用中なら、docker が失敗するので、使用中のものを消さずに済む）。失敗したら、消せなかった名前と「ほかのペインで sigil を使っていないか確かめてください」をエラーにする。
6. 「領域 <名前> を浄化しました」。

- `-y` などの確認を飛ばすオプションは作らない（消したものは戻らないため。必要になったら足す）。
- 名前とパスは、表示の前に `ui.EscapeLine` で、制御文字（Cc）と書式の文字（Cf。双方向の書式文字や幅のない文字）、改行・タブを見える形（`^[`、`<U+202E>` など）に直す（`sigil commit` のファイル名と同じ。clone したリポジトリのフォルダ名で、消す対象の表示を偽装させないため。取り除くのではなく見せるので、偽装されていることにも気づける）。
- APFS では、大文字小文字や Unicode の正規化（NFC / NFD）が違う書き方でも同じフォルダになるが、パスの文字列が違えば別のプロジェクト（別のボリューム）として扱われる。安全側に分かれるので、そのままにする（README に一言書く）。
- `sigil -- purge` はコンテナの中で `purge` を実行する（ほかのサブコマンドと同じ）。

### sigil-check

- 「ツール」の欄で `~/go/bin`・`~/.cargo/bin` をイメージの外として扱う今の判定（11 章）は変えない。
- #23 で #7 に回した「PATH 上の書き込める場所にある、イメージのコマンドと同じ名前のもの」を ✗ にする点検は、足さない。置けるのは、同じプロジェクトのコードか、フェーズ 2・3 まで残る共有ボリューム（`sigil-claude`・`sigil-nvim-*`）を通じてこのコンテナの中で動いたコードだけになる。どちらもコンテナの中で何でもでき、置かれるのは実行のあとなので、点検は防御にならない（22・23 章で共有のボリュームはなくなり、置けるのは同じプロジェクトのコードだけになった）。

### 受け入れるリスク

- ディスクの使用量は、プロジェクトの数に比例して増える（Go・Rust のキャッシュは数 GB になりうる）。`sigil purge` と README で、消し方を案内する。
- プロジェクトごとに、1 回目は MCP サーバー（`uvx` / `npx`）や依存のダウンロードが走る。
- フェーズ 2・3 まで、共有ボリュームを通じて**ほかのプロジェクトのコンテナでコードを実行できる**経路が残る: `sigil-claude` の `settings.json` の hooks やプラグイン（Claude Code の起動で実行）、`sigil-nvim-data` のプラグイン・mason が入れた LSP などの実行ファイル・lazy-rocks の `.so`（Neovim の起動で実行）。データが読めるだけではない（22・23 章で塞いだ）。
- これまで共有していた `sigil-claude`・`sigil-nvim-*` は、すでに汚染されている可能性がある。この変更では作り直さない。不安があれば、README の手順で作り直す（Claude Code はログインし直し、Neovim はプラグインを入れ直しになる）。
- **コンテナ同士のネットワークは分けていない**。すべてのコンテナが docker の既定の bridge にあり、コンテナ同士の通信が許されている。A のコードは、B のコンテナが `0.0.0.0` で待ち受けているもの（開発サーバー、DB、`node --inspect=0.0.0.0` など）に接続でき、認証のないサービスなら B のデータを読んだり、B の中でコードを実行したりできる。Docker Desktop では、`host.docker.internal` を通じて、B が `127.0.0.1` に公開したポートにも届く可能性がある（未確認）。プロジェクトごとのユーザー定義ネットワーク（ボリュームと同じくラベル付き）で分ける案を、issue #40 で扱う（26 章で分けた。公開していないポートには届かなくなったが、公開したポートには今も届く）。
- 移行のあいだ、layout 2 の古いコンテナが残っていれば、それらのあいだでは `sigil-cache`・`sigil-go`・`sigil-cargo` を通じた経路が続く。古い sigil のバイナリで入ると、共有ボリュームがまた使われる。

### テスト（13 章に足す）

- `docker run` の引数に `sigil-cache`・`sigil-go`・`sigil-cargo` が含まれず、`<コンテナ名>-cache` などが正しいマウント先にある。`sigil.layout=3`。
- ボリュームの準備: ないときは `--label sigil.project=<パス>` 付きで作る（パスにカンマ・`=`・タブ・空白・日本語を含む場合も argv の 1 要素）。ラベルが一致すれば作らずに使う。ラベルが違う・ない・末尾の空白や改行だけが違うときはエラーで、`docker run` を呼ばない。`volume ls` が失敗したら（docker に接続できない）コンテナを作らない。`name=` の部分一致で別の名前が出ても、あるとはみなさない。
- `sigil stop`: ボリュームを消さない。ボリュームがあるときだけ案内を出す。
- `sigil purge`: 端末なし → 中止して何も消さない。`n` → 何も消さない。`y` → コンテナを消してから、名前とラベルの両方が完全一致するボリュームだけを `-f` なしで消す。消さないもの: 前方一致はするが 3 つの名前のどれでもないボリューム（`foo` に対する `foo-1a2b3c4d-x` のもの）、名前は合うがラベルが違う・ないもの、ラベルの違うコンテナ。何もなければ確かめずに終了コード 0。`docker volume rm` の失敗はエラー。表示から双方向の書式文字が取り除かれる。
- `sigil -- purge` はコンテナの中で実行される。

### 実機での検証（14 章に足す）

一時フォルダにテスト用プロジェクトを 2 つ（A、B）作り、`SIGIL_IMAGE=sigil:dev-test` で確かめる。`/dev/tty` が要る `sigil purge` は、ユーザーに cmux のペインで実行してもらう。

1. A で `sigil -- sh -c 'touch ~/.cache/a ~/go/bin/a ~/.cargo/bin/a'`。B では、どれも見えない。
2. A の `~/.cache`・`~/go`・`~/.cargo` が dev ユーザーの所有で、`go install` と `cargo install` が動く。イメージの `~/.cache`・`~/go`・`~/.cargo` に何が入っているかも確かめる（空のボリュームは初回にイメージの中身をコピーし、その後のイメージの更新を覆い隠すので、ツールが入っていれば `/usr/local/...` に移すことを決める）。
3. `docker volume inspect` で、A のボリュームに `sigil.project=<A のパス>` が付いている。
4. A で `sigil stop` → 案内が出る。もう一度入ると、`~/.cache/a` が残っている。
5. A で `sigil purge` → `n` では何も消えない。`y` で A のコンテナとボリュームだけが消え、B のものと既存の `sigil-*` は残る。
6. `docker volume create <A のコンテナ名>-cache`（ラベルなし）を作ってから A に入ると、エラーでコンテナが作られない（確かめたら、そのボリュームを消す）。

### README

- `sigil purge` の使い方と、`sigil stop` との違い。
- 移行: すべてのプロジェクトで `sigil stop` してから入り直すこと。`sigil ls` と `docker ps -a --filter label=sigil.layout=2` で古いコンテナが残っていないか確かめてから、`docker volume rm sigil-cache sigil-go sigil-cargo` で古い共有ボリュームを消してよいこと（中身は移さない）。古い sigil のバイナリ（別の場所に入れたものなど）を消すこと。
- 共有していた `sigil-claude`・`sigil-nvim-*` が汚染されている不安があるときの作り直し方（ログインとプラグインの入れ直しになる）。
- ディスクの使用量が増えることと、`docker system df -v` での確かめ方。
- フォルダを別の書き方（大文字小文字など）で開くと、別のプロジェクトとして扱われ、`sigil purge` でも見つからないこと。

## 22. Claude Code の設定をプロジェクトごとにする（issue #7 フェーズ 2）

### 目的

`~/.claude`（`CLAUDE_CONFIG_DIR`）は、全プロジェクト共有の `sigil-claude` に置いていた。あるプロジェクトのコードが次のことをできた。

| 経路 | できたこと |
|---|---|
| `~/.claude/settings.json` の hooks、`~/.claude/plugins` | ほかのプロジェクトで Claude Code を起動したときに、そのコンテナでコードを実行する |
| `~/.claude/projects/` | ほかのプロジェクトの会話の履歴（コードや、会話に出た秘密を含みうる）を読む |
| ログイン情報 | 読む（共有をやめても、そのコンテナのものは読める。下の「受け入れるリスク」） |

`~/.claude` をプロジェクトごとのボリュームにして、これらを塞ぐ。利用者が全プロジェクトで共通にしたいもの（ログイン、全体の `CLAUDE.md`、MCP サーバー、プラグイン、skills）は、コンテナから書き換えられない経路で配る。

### やらないこと

- 会話の履歴をプロジェクトをまたいで集計すること。あとから、ラベル `sigil.project` で `<コンテナ名>-claude` を集め、プロジェクトのコードを入れない使い捨てのコンテナに読み取り専用でマウントして行える（別の issue で扱う）。
- claude.ai のコネクタ（claude.ai で登録したリモートの MCP）。`CLAUDE_CODE_OAUTH_TOKEN` では使えない。利用者は Claude Code ではほぼ使わない（利用者の判断）。
- Neovim（フェーズ 3）、隔離領域（フェーズ 4）。

### やってはいけないこと

- ホストの `~/.claude`（ホストの Claude Code のログイン情報・履歴）をマウントする。
- 共通の設定を、コンテナから書き換えられる状態でマウントする。
- 既存の `sigil-claude` を消したり、中身をプロジェクトごとのボリュームに移したりする。

### 考えた方法

| 方法 | 結果 |
|---|---|
| **ホストのフォルダを、Claude Code の管理用ディレクトリ（`/etc/claude-code`）として読み取り専用でマウントする** | 採る（利用者の判断）。`CLAUDE.md`、`managed-settings.json`（`extraKnownMarketplaces`、`enabledPlugins`。MCP サーバーはプラグインに入れたものが一緒に入る）、`.claude/skills/` をすべて置ける。プラグインは「どれを使うか」だけを共通にし、本体は各プロジェクトが自分でダウンロードするので、プラグインのコードを書き換えてもほかに広がらない |
| 個々のファイルを `~/.claude` の中に読み取り専用で重ねる | 採らない。MCP の登録（`~/.claude.json`）とプラグインの有効化（`settings.json`）は Claude Code が実行中に書き込むファイルにあり、読み取り専用にできない |
| ひな形のボリュームを、新しいプロジェクトのボリュームに一度だけ複製する | 採らない。ひな形を更新する専用のコンテナとコマンドが要り、複製のあとはばらばらになる |

### ボリューム

- `ProjectVolumes`（21 章）に `<コンテナ名>-claude` → `/home/dev/.claude` を足す。作るときのラベルの確かめ、`sigil stop` の案内、`sigil purge` は 21 章のまま、このボリュームにも働く（purge で会話の履歴も消える）。
- `sigil-claude` は `docker run` に渡さない。
- `sigil.layout` を `4` に上げる（マウントが変わるので、古いコンテナは作り直してもらう）。

### 初回の画面

空の `~/.claude` では、トークンを渡していても、Claude Code が起動のたびにテーマを選ぶ初回の画面を出す（実機で確かめた）。`.claude.json` に `{"hasCompletedOnboarding":true}` があれば出ない（フォルダを信頼するかの確認は、今までどおりプロジェクトごとに 1 回出る）。

- イメージの `/home/dev/.claude/.claude.json` に `{"hasCompletedOnboarding":true}` を置く（Dockerfile。dev ユーザーの所有、0644）。Claude Code のインストーラーより**後**に書く（インストーラーが `/home/dev/.claude` に書いたもの、たとえば利用者ごとの ID を含む `.claude.json` が、全プロジェクトのボリュームに同じ内容で写らないように）。イメージの `/home/dev/.claude` に `.claude.json` 以外がないことを、実機の検証で確かめる。空の名前付きボリュームは、初回のマウントでイメージの中身を写すので、新しいプロジェクトのボリュームに入る。sigil のコードは変えない。
- すでに中身のあるボリュームには写らない（そのボリュームでは、すでに初回の画面を済ませている）。

### 共通の設定

- 置き場所: `$XDG_CONFIG_HOME/sigil/claude/`（既定 `~/.config/sigil/claude/`）。全体設定と同じフォルダに置く。
- あれば、全コンテナの `/etc/claude-code` に `:ro` でマウントする。なければマウントしない。
- 確かめること（どれかに当てはまれば、エラーで終了し、コンテナを作らない）:
  - フォルダそのものがシンボリックリンクである（`os.Lstat`）。ホストの `~/.claude` などへのリンクで、ホストの Claude Code の履歴やログイン情報をマウントさせないため。
  - フォルダではない。持ち主が実行ユーザーではない。グループかほかのユーザーが書き込める（`g+w` / `o+w`）。
  - 上の階層を含めて `filepath.EvalSymlinks` で解決したパスが、守る場所（ホストの `~/.claude`、`~/.claude.json`、5 章の秘密情報の場所。ただし `$XDG_CONFIG_HOME/sigil` そのものは除く）であるか、その中にあるか、それを含む。
  - 解決したパスに `:` がある（5 章と同じ）。
  - フォルダの中（深さ 8 まで）に、シンボリックリンクがある。中のリンクはコンテナの中で解決されるのでホストのファイルは見えないが、たとえば `ln -s ~/.claude/CLAUDE.md` は、コンテナの中では、プロジェクトが書き込める `/home/dev/.claude/CLAUDE.md` を指す。共通の設定のつもりが、プロジェクトのコードに決められてしまう。実体のファイルを置いてもらう。
  - 中に、グループかほかのユーザーが書き込めるファイル・フォルダがある。
- 中に、ハードリンク（リンク数が 2 以上の通常のファイル）があれば、注意を出す（エラーにはしない）。ホストの `~/.claude` のファイルなどの中身を、全コンテナに見せることになるため。
- docker には、解決したパスを渡す（`-v <解決したパス>:/etc/claude-code:ro`）。`--mount` は使わない（値が CSV として解釈され、パスのカンマからマウントの指定を差し込めるため。21 章と同じ）。`-v` は、マウント元がないとホストに空のフォルダを作るが、確かめた直後に渡すので、ないことはない。
- 解決したパスを、ラベル `sigil.claude`（なければ空）に残す。停止中のコンテナを `docker start` する前に、20 章と同じく確かめ直す（docker は起動のたびにマウント元を解決し直すので、作成のあとにリンクへ差し替えられていれば、ホストの `~/.claude` が見えてしまう）。確かめ直すのは、上の確かめ（フォルダの中を含む。作ったあとで中にリンクを足されても、起動のたびに渡さないため）と、解決したパスがラベルと同じであること。ただし「`~/.config` の中なら sigil の設定フォルダの中」の判定は省く（作ったあとで `XDG_CONFIG_HOME` を変えると、フォルダが動いていなくても外と判定されるため。途中がリンクに替わっていないことは 1 段ずつ確かめる）。違えば起動せず、`sigil stop` してから作り直すよう案内する。作成時にフォルダがなかったコンテナは、あとでフォルダを作ってもマウントされない（作り直しの案内に含める）。案内は、作成時の確かめが通るときだけ出す（通らないのに作り直すと、コンテナを作れなくなるため）。
- 読み取り専用なので、Claude Code の画面の中で `/plugin install` や `/mcp add` をしても、そのプロジェクトの `~/.claude` にしか入らない。全プロジェクトで使うものは、ホストのファイルに書く（README）。
- `managed-settings.json` は、Claude Code の設定の中で一番優先される。プロジェクトの `.claude/settings.json` で上書きできない。利用者が自分で書くものなので、そのまま受け入れる。README で次を案内する（sigil のコードでは防げない）。
  - 秘密（`env` や MCP のヘッダーのトークン）を書かない。全コンテナから読める。トークンの要るもの（GitHub の MCP など）は、使うプロジェクトの中で設定し、値はそのプロジェクトの `.sigil` で渡す。
  - hooks・`apiKeyHelper`・MCP サーバーの `command` は絶対パス（`/usr/local/bin/...`）で書く。PATH の先頭の `~/.local/bin`・`~/go/bin` などは、そのプロジェクトのコードが書き込める。
  - マーケットプレイスや MCP サーバーの場所に、ローカルのパス（`/workspace` の中や、共有の `~/.local/share/nvim`）を書かない。GitHub などの取得元だけにする。
  - `permissions.defaultMode: bypassPermissions` や広い `allow` を書かない。信頼できないリポジトリを含む全プロジェクトに効く。

### ログイン

- 新しいコードは足さない。全体設定（`~/.config/sigil/config`）に `env CLAUDE_CODE_OAUTH_TOKEN` と書き、値は `secrets.env` に `op://`（7 章）か `keychain://`（19 章）で置く。トークンは `claude setup-token` で作る（README）。
- トークンは、そのコンテナで動くプロジェクトのコードからも読める（今までも、`sigil-claude` のログイン情報は全プロジェクトのコードから読めた）。Claude Code が実行する子プロセス（Bash、第三者の MCP サーバー）の環境にも入る。
- 全体設定に書くので、全プロジェクトに同じトークンが渡る。どれか 1 つのプロジェクトが漏らせば、全プロジェクトのものが漏れたのと同じ。漏れたと思ったら claude.ai 側で取り消し、作り直す（README）。
- 値はコンテナを作るときに固定される。トークンを取り替えたら、全コンテナを `sigil stop` して作り直す。
- トークンの有効期限と権限の範囲は、README を書くときに公式の資料で確かめて書く。

### sigil-check

「結界」の欄に、`/etc/claude-code` があれば、書き込めないこと（`EROFS`）を確かめる項目を足す（Neovim の設定と同じ判定）。

```
✓ 神託（Claude Code の共通設定）は読み取り専用
✗ 神託（Claude Code の共通設定）に書き込める
```

### 既存のコンテナと移行

- `sigil-claude` には触れない。README で、プロジェクトをまたいだ集計などに使うなら残しておくこと、要らなくなったら `docker volume rm sigil-claude` で消してよいことを案内する。
- `sigil-claude` の中身は信頼できない（全プロジェクトのコードが書き換えられた）。README で次を案内する。
  - 中のログイン情報（`.credentials.json`）は、全プロジェクトのコードが読めたので、持ち出されているかもしれない。ボリュームを消しても無効にならないので、claude.ai 側でそのセッションを取り消す。
  - `CLAUDE_CONFIG_DIR` に向けて使わない。`settings.json`・`plugins/`・`.credentials.json` を新しいボリュームに写さない（汚染された hooks などが動くため）。
  - 将来の集計の機能でも、履歴は信頼できない入力として扱い、ホストで表示する前に制御文字を取り除く。
- 移行の手順: 共通の設定を `~/.config/sigil/claude/` に書き、トークンを全体設定に登録し、動いている古いコンテナも含めて各プロジェクトで `sigil stop` してから入り直す。

### 受け入れるリスク

- プロジェクトのコードは、そのコンテナに渡したトークンを読める（共有をやめる前と同じ）。
- プラグインは、プロジェクトごとに 1 回目にダウンロードされる。
- 共通の設定（`CLAUDE.md`、skills、`managed-settings.json`）は全コンテナから読める。秘密を置かない。
- フェーズ 3 まで、`sigil-nvim-*` を通じてほかのプロジェクトのコンテナでコードが動けば、そのプロジェクトの `~/.claude`（履歴・hooks）とトークンに届く。22 章で塞ぐのは、`~/.claude` を直接共有する経路だけ（この経路は 23 章で塞いだ）。

### テスト（13 章に足す）

- `docker run` の引数に `sigil-claude` がなく、`<コンテナ名>-claude:/home/dev/.claude` がある。`sigil.layout=4`。
- 共通の設定: フォルダがあれば `-v <解決したパス>:/etc/claude-code:ro` と `--label sigil.claude=<解決したパス>`、なければマウントせずラベルは空。フォルダがシンボリックリンク・フォルダでない・持ち主が違う・`g+w`/`o+w`・上の階層のリンクを解決すると守る場所（ホストの `~/.claude` など）・パスに `:`・中にシンボリックリンク・中に書き込めるファイル → エラーで、`docker run` を呼ばない。中のハードリンクは注意だけ。
- 停止中のコンテナの起動: ラベル `sigil.claude` のパスがリンクに差し替えられた・消えた・持ち主が変わった → 起動しない。ラベルが空なら確かめない。
- `ProjectVolumes` が 4 つになり、purge が `-claude` も消す。
- イメージ: Dockerfile が `/home/dev/.claude/.claude.json` に `hasCompletedOnboarding` を置く（`image/embed_test.go`）。
- sigil-check: `/etc/claude-code` が読み取り専用・書き込める・確かめられない、ないときは項目を出さない。

### 実機での検証（14 章に足す）

1. 一時フォルダの `XDG_CONFIG_HOME` に `sigil/claude/CLAUDE.md`・`.claude/skills/x/SKILL.md`・`managed-settings.json`（`extraKnownMarketplaces` と `enabledPlugins` に 1 つ）を置き、プロジェクト A・B で入る。どちらでも `/etc/claude-code` が読め、`touch` は失敗する。`sigil check` の新しい項目が ✓。
1. Claude Code に実際に効いていることを確かめる（`/memory` に `CLAUDE.md`、skills の一覧に `x`、`/mcp` にサーバー）。知らないキーは黙って無視されるため。`/dev/tty` が要るので、利用者に cmux のペインで確かめてもらう。
1. イメージの `/home/dev/.claude` に `.claude.json`（`hasCompletedOnboarding` だけ）以外がない。
2. A で `~/.claude/x` を作る。B では見えない。
3. 新しいプロジェクトで `claude` を起動すると、テーマの画面が出ず、フォルダの信頼の確認から始まる（`/dev/tty` が要るので、利用者に cmux のペインで確かめてもらう。トークンを渡すときも同じ）。
4. `sigil/claude` をシンボリックリンクにすると、エラーでコンテナが作られない。作成後に、停止したコンテナの `sigil/claude` をリンクに差し替えると、起動しない。
5. `sigil purge` で `-claude` も消える。

### README

- 共通の設定の置き方（`CLAUDE.md`、skills、`managed-settings.json` の MCP・プラグインの例）と、画面の中で入れたものはそのプロジェクトだけに入ること。
- ログイン（`claude setup-token`、全体設定と `secrets.env`）。claude.ai のコネクタは使えないこと。
- 移行（上）。
- 「GitHub MCP（リモート版）は勧めません」の理由（`sigil-claude` を全プロジェクトで共有している）を、今の状態に合わせて直す。
- 共通の設定のフォルダには、リンクではなく実体のファイルを置くこと。

設計書の、ほかの章の今の状態の記述（8 章の `docker run` の引数の一覧と `sigil.layout`、11 章・21 章の「共有のまま残る `sigil-claude`」）も、実装のときに合わせて直す。

## 23. Neovim のデータと状態をプロジェクトごとにする（issue #7 フェーズ 3）

### 目的

`~/.local/share/nvim`（`sigil-nvim-data`）と `~/.local/state/nvim`（`sigil-nvim-state`）は、全プロジェクトで共有する最後のボリュームだった。あるプロジェクトのコードが次のことをできた。

| 経路 | できたこと |
|---|---|
| `~/.local/share/nvim/lazy`（プラグイン本体） | プラグインの Lua を書き換え、ほかのプロジェクトで Neovim を開いたときに、そのコンテナでコードを実行する |
| `~/.local/share/nvim/mason`（mason が入れた LSP・フォーマッターなどの実行ファイル） | 同上。ファイルを開いたときや保存のときに実行される |
| `~/.local/share/nvim/lazy-rocks`（luarocks のネイティブの `.so`）、`site/parser`（treesitter のパーサーの `.so`） | 同上。Neovim のプロセスに読み込まれる |
| `~/.local/state/nvim`（shada・undo・swap・ログ） | ほかのプロジェクトで編集した内容（コマンドの履歴、レジスタ、取り消しの履歴、編集中のファイルの写し）を読む |

ほかのプロジェクトのコンテナでコードが動けば、そのプロジェクトのコード・`~/.claude`（22 章）・渡した環境変数（トークンを含む）に届く。この 2 つをプロジェクトごとのボリュームにして、共有のボリュームをなくす。

### やらないこと

- プラグインを全プロジェクトで共有したまま、書き換えられないようにすること（下の案 B）。
- 隔離領域（フェーズ 4）。
- 神託のプラグインが使う LSP（typescript・gopls・rust-analyzer）をイメージに入れること（22 章の実機の確かめの残り。別に扱う）。

### やってはいけないこと

- 既存の `sigil-nvim-data`・`sigil-nvim-state` を消したり、中身をプロジェクトごとのボリュームに移したりする（中身は信頼できないので、移すと汚染も移る）。
- ホストの `~/.config/nvim` を書き込める状態でマウントする（20 章のまま `:ro`）。

### 考えた方法

| 方法 | 結果 |
|---|---|
| **案 A: 両方ともプロジェクトごとのボリュームにする** | 採る（利用者の判断）。21 章の仕組み（ラベル付きで作る、`sigil stop` の案内、`sigil purge`）に 2 つ足すだけで済む |
| 案 B: プラグイン（`lazy/`）だけを、専用のコマンドで更新する共有のボリュームにし、ふだんは `:ro` で重ねる。mason・treesitter・state はプロジェクトごと | 採らない。実機では、`lazy/` を `volume-subpath` と `readonly` で重ねても、ヘッドレスの起動は通った。ただし、更新用のコンテナとコマンドという新しい信頼の経路が増え、入れ子のマウントが要り、lazy の checker の fetch やプラグインの `build` は書き込みに失敗する見込み（ヘッドレスでは表に出ず、確かめていない）。1 回目のダウンロードを省けるだけで、仕組みの大きさに見合わない |
| 共有のまま、PATH や読み込みの順を変える | 採らない（21 章と同じ）。Lua のプラグインや `.so` の読み込みは PATH と関係がない |

### ボリューム

- `ProjectVolumes`（21 章）に、`<コンテナ名>-nvim-data` → `/home/dev/.local/share/nvim` と `<コンテナ名>-nvim-state` → `/home/dev/.local/state/nvim` を足す（順は `-cache`、`-go`、`-cargo`、`-claude`、`-nvim-data`、`-nvim-state`）。作るときのラベルの確かめ、`sigil stop` の案内、`sigil purge` は 21 章のまま、この 2 つにも働く。
- `sigil-nvim-data`・`sigil-nvim-state` は `docker run` に渡さない。
- `sigil.layout` を `5` に上げる（マウントが変わるので、古いコンテナは作り直してもらう）。
- イメージの `/home/dev/.local/share/nvim`・`/home/dev/.local/state/nvim` は空で、dev ユーザーの所有（実機で確かめた）。空の名前付きボリュームは初回にイメージの中身を写すので、ここに何かを置くと全プロジェクトに同じものが入る。置かないこと。

### 1 回目の起動（実機で測ったもの）

利用者の LazyVim の設定で、空のボリュームから:

- プラグイン（`Lazy! restore`）: 約 11 秒、157MB
- mason のツール 11 個と treesitter のパーサー 27 個: 約 21 秒、155MB と 14MB

1 プロジェクトあたり、およそ 30 秒と 330MB。2 回目からは今と同じ速さ。

### プラグインの版

lazy.nvim は、ロックファイル（`lazy-lock.json`）の版でプラグインを入れる。ロックファイルの場所は、利用者の Neovim の設定で決まる。

- 既定は `~/.config/nvim/lazy-lock.json`。コンテナでは `:ro` なので、プロジェクトごとのボリュームでもホストの版がそろう。コンテナの中の `:Lazy update` は、プラグインを新しくするが、ロックファイルは書けない。
- 設定でロックファイルを `stdpath("data")` に置いている場合（たとえば `$SIGIL` があるときだけ）、ロックファイルはプロジェクトごとのボリュームに入る。1 回目は、その時点の最新を入れる。プロジェクトによって版がずれうる。

どちらも sigil のコードでは変えない（利用者の設定）。README で、版をそろえたいときはホストのロックファイルを使う設定にすることを案内する。

### ホストの Neovim の設定（`~/.config/nvim`）

`~/.config/nvim` は、全コンテナに `:ro` でマウントされ、ホストの Neovim も読む（20 章の前からのもの）。dotfiles のリポジトリへのシンボリックリンク（`~/.config/nvim -> ~/src/dotfiles/nvim`）にしていることが多い。5 章の「守る場所」は `~/.config` の中を拒否するが、リンクの実体（`~/src/dotfiles`）は `~/.config` の外なので、これまでプロジェクトとして開けた。そのプロジェクト（dotfiles 自身や、`~/src` のような親のフォルダ）のコードが設定の Lua を書き換えると、ほかの全プロジェクトのコンテナと**ホストの** Neovim で実行される（セキュリティレビュー M1）。共有のボリュームをなくしたあとに残る、プロジェクトをまたぐ経路なので、ここで塞ぐ。

- 5 章の `CheckSafe` で、ホームの下の守る場所の中にあるシンボリックリンクの実体も守る場所にする。`~/.config/nvim` だけでなく、`~/.config/gh`（トークン）や `~/.config/sigil/config` などを dotfiles に置いている場合も同じく塞がる。`ro`（20 章）も `CheckSafe` を通るので、同じく拒否される。
- `~/.config` は深さ 4 まで降りる（stow でファイルごとにリンクした `~/.config/nvim/lua/plugins/x.lua` が収まる深さ）。ほかの守る場所は直下だけを見る（`~/Library` は大きいため）。探すときにリンクはたどらない。直下の項目は上限なしに必ず見る。2 段目より深いところは、`~/.config` の直下のフォルダごとに、見る項目を 5000 までにする（入るたびに走るため。利用者の環境の `~/.config` は深さ 4 までで約 1000、1 回の確かめは約 10〜20ms）。上限を直下や、ほかのフォルダと共有すると、前のほうの大きなフォルダ（gcloud のログなど）で使い切り、後ろの `~/.config/nvim` やその中のリンクを見落とす（セキュリティレビュー）。1 つのフォルダの中で 5000 を超えた先のリンクは見ない（受け入れるリスク）。
- リンクの先がまだない（`~/.config/nvim -> ~/src/dotfiles/nvim` で `nvim` がない）ときや読めないときも、そこから先のパスを守る。守らないと、`~/src/dotfiles` を開いたコードに `nvim` を作られ、ホストの Neovim に読ませられる。
- リンクの先は、パスの要素ごとに 1 つずつ解決し、途中で出会ったリンクの場所をすべて守る。数珠つなぎ（`~/.config/nvim -> ~/src/dotfiles/nvim -> ~/store/nvim`）の途中のリンク（`~/src/dotfiles/nvim`）も、パスの途中のフォルダのリンク（`~/.config/nvim -> ~/src/dotfiles/linkdir/nvim` の `linkdir`）も含む。最後の実体だけを守ると、途中のリンクを開けるフォルダのコードに張り替えられる。守る場所そのもの（`~/.config` など）がリンクのときも同じ。
- エラーには、原因のリンクを「（<実体>、<リンク> のリンクの先）」の形で添える。
- 読めないフォルダは飛ばし、エラーにはしない。フォルダの途中で読めなくなっても、読めた分は確かめる（守る場所の判定のための追加の確かめで、そこで止めると、関係のない壊れたリンクで sigil が使えなくなるため）。壊れたリンクは飛ばさず、上のとおり先のパスを守る（そのパスを含むフォルダだけが開けなくなる）。
- マウントは今までどおり `-v <home>/.config/nvim:...:ro`（リンクのまま）。リンクは `~/.config` の中にあってコンテナからは書き換えられず、実体とその親はプロジェクトとして開けなくなるので、docker が起動のたびに解決し直しても、別の場所には替わらない。
- 変更の前に dotfiles（またはその親）をプロジェクトとして使っていた場合、次からはエラーになる。そのコンテナとボリュームは `sigil stop` / `sigil purge` では消せない（プロジェクトを特定する前に止まる）ので、README で `docker rm` / `docker volume rm` の消し方を案内する。

### `sigil purge` の表示

消す一覧に `<コンテナ名>-nvim-state` があれば、その行の下に「Neovim の swap・undo（保存していない編集を含む）も消えます」と出す（セキュリティレビュー L4）。

### 既存のコンテナと移行

- `sigil-nvim-data`・`sigil-nvim-state` には触れない。README で、すべてのプロジェクトで `sigil stop` してから `docker volume rm sigil-nvim-data sigil-nvim-state` で消してよいことを案内する。docker は、止まっているものを含め、どれかのコンテナが使っているボリュームを消さないので、この順にすれば古いコンテナが残っていても消えない（その場合は、残っているコンテナを確かめてもらう）。
- 古い layout のコンテナが残っているあいだは、それらのあいだで `sigil-nvim-*` を通じた経路が続く（`sigil` は古いコンテナに入らないが、コンテナの中で動いているプロセスは止まらない）。

### 受け入れるリスク

- プロジェクトごとに、1 回目の起動でプラグインと mason のツールのダウンロードが走る（上の数字）。ディスクの使用量はプロジェクトの数に比例して増える。
- プラグインそのもののサプライチェーン（GitHub の取得元が乗っ取られるなど）は、今までと同じく防がない。プロジェクトごとにしたので、取得した時点（プラグイン、mason のツール、treesitter のパーサーの版）がプロジェクトごとにずれる。
- ボリュームはプロジェクトのパスで決まる（21 章）。信頼できないリポジトリを消したあと、同じパスに別のリポジトリを置くと、前のボリューム（プラグインや実行ファイルを含む）をそのまま使う。README で、パスを使い回す前に `sigil purge` するよう案内する（21・22 章のボリュームも同じ）。
- 全プロジェクトのコンテナに同じものが見えるのは、神託（22 章）とホストの `~/.config/nvim` で、どちらも `:ro`。共有の書き込めるボリュームはなくなる。

### テスト（13 章に足す）

- `docker run` の引数に `sigil-nvim-data`・`sigil-nvim-state` がなく、`<コンテナ名>-nvim-data:/home/dev/.local/share/nvim` と `<コンテナ名>-nvim-state:/home/dev/.local/state/nvim` がある。`sigil.layout=5`。
- `ProjectVolumes` が 6 つになる。ラベルのない `<コンテナ名>-nvim-data` があれば、エラーで `docker run` を呼ばない。
- `sigil stop`: `-nvim-*` だけが残っていても案内を出す。`sigil purge`: `-nvim-*` だけがあれば、それを消す。`-nvim-state` があるときだけ swap・undo の行を出す。
- `CheckSafe`: `~/.config/nvim` が `~/src/dotfiles/nvim` へのリンクのとき、`~/src/dotfiles`・`~/src`・`~/src/dotfiles/nvim` を拒否し、`~/src/app` は通す。壊れたリンクがあっても、ほかの判定は今までどおり。

### 実機での検証（14 章に足す）

1. A で `~/.local/share/nvim/a` と `~/.local/state/nvim/a` を作る。B では見えない。どちらのコンテナにも `sigil-nvim-*` のマウントがなく、`sigil.layout=5`。
2. `docker volume inspect` で、A の `-nvim-data` に `sigil.project=<A のパス>`。A の中で、2 つのフォルダが dev の所有。
3. A で `sigil nvim .`（利用者に cmux のペインで）: プラグインが入り、LSP が動く。2 回目はすぐ起動する。
4. layout 4 のコンテナが残っているプロジェクトで入ると、作り直しの案内が出る。
5. `sigil stop` で案内が出て、`sigil purge` で A の `-nvim-*` だけが消える。一覧に swap・undo の行が出る。
6. 一時フォルダに `home/src/dotfiles/nvim` と、`HOME` を一時フォルダの `home` にした `~/.config/nvim` のリンクを作り、`home/src/dotfiles` と `home/src` で sigil を実行するとエラーで、docker を呼ばない。

### README

- Neovim のデータと状態がプロジェクトごとになったこと。1 回目の起動の時間とディスクの目安。
- 移行（上）。
- プラグインの版（上）。
- パスを使い回す前に `sigil purge` すること（上）。
- `~/.config` の中のリンクの実体（dotfiles）は、プロジェクトとして開けないこと。以前に開いていたら、そのコンテナとボリュームを `docker rm` / `docker volume rm` で消すこと。

## 24. 外部コマンドの呼び出しと表示の無害化（issue #24 PR 1）

### 問題

- 外部コマンドを呼ぶ仕組みが 2 つあった。`docker.Runner`（`docker.ExecRunner`）は、どの呼び出しにも `os.Stdin` をつないでいた。`project.Resolve` に渡す `git rev-parse --show-toplevel` もこれで呼んでいたので、信頼できないリポジトリの中で動く git に端末の入力が渡っていた。`gitcommit.Runner` は、入力と環境変数を呼ぶ側が明示したときだけ渡す形だった。
- `ui.Sanitize`（フォルダ名・コンテナ名・状態の表示に使う）は C0 / DEL / C1 しか取り除かず、U+202E（向きの上書き）や U+200B（幅ゼロ）が残った。フォルダ名で見た目を偽れた。

### 外部コマンドの呼び出し: `internal/runner`

```go
type Opts struct {
	Env    []string  // os.Environ() の後ろに足す（同じ名前は後のものが勝つ）
	Stdin  io.Reader // nil なら何もつながない（/dev/null）
	Stdout io.Writer // nil なら捨てる
	Stderr io.Writer // nil なら捨てる
}
type Runner interface{ Run(name string, args []string, o Opts) error }
type Exec struct{} // os/exec で実行する本物
```

- `docker.Client`・`gitcommit.Git`・`gitcommit.RunHook`・`app` は、すべて `runner.Runner` を使う。`app.Deps` も `Runner` 1 つにまとめる（`Cmd` はなくす）。
- `docker.EnvRunner` はなくす。`docker.Client.Create` は、シークレットの値を `Opts.Env` で渡す（argv には名前だけ。今までどおり）。
- 入力は、要る呼び出しだけが明示して渡す。洗い出した結果:

| 呼び出し | 入力 | 理由 |
|---|---|---|
| `docker build`（`sigil build`） | `os.Stdin` | 利用者が付けた引数で、Dockerfile を標準入力から読むことがある（`sigil build -f - ...`）。利用者が自分で打つコマンドで、ビルドコンテキストはホストのもの |
| `docker run -d`・`start`・`rm`・`ps`・`image inspect`・`volume ...` | なし | 入力を読まない |
| `docker exec`（WakaTime の設定。`-i` なし） | なし | `-i` がないので、docker は入力をつながない |
| `docker exec -i`（`sigil commit` のフック） | 銘など、sigil が作った内容だけ | 今までどおり |
| `git`（`sigil commit`）・`delta` | 今までどおり | もともと明示していた |

- 環境変数は今までどおり sigil の環境を引き継ぐ（docker が `-e NAME` の値を読むため）。
- 次のものは `runner` を通さない:
  - `syscall.Exec` で置き換える経路（`docker exec`、`op run`）。プロセスそのものを置き換えるので、Runner の形に合わない。
  - `Deps.Security`（キーチェーンを読む `/usr/bin/security`、19 章）。時間切れ・`Setsid`・空の環境・作業フォルダ `/`・出力の上限という専用の隔離が要り、環境を「足す」`Opts.Env` では表せない。
  - `Deps.Pager`（`less`）。端末に直接出し、テストでは画面の内容だけを見るため、関数のまま差し替える。

### プロジェクトの特定に git を使わない

設計段階のセキュリティレビュー（下）で、以前からの穴が見つかった。`project.Resolve` は `git rev-parse --show-toplevel` の答えをそのままプロジェクトにしていた。git の答えは `.git/config` の `core.worktree` や、`.git` ファイルの `gitdir:` で変えられ、どちらもコンテナのコードが書ける。`core.worktree` に `~/Documents/github.com` のような、ほかのプロジェクトを含むフォルダを書くと、次の `sigil` でそこを書き込み可能でマウントさせられた（一時フォルダで再現した。`gitcommit.SafeConfig` を付けても変わらない）。最上位の `.git` は読み取り専用なので書き換えられないが、git リポジトリではないプロジェクトでは最上位に `.git` を新しく作れ、リポジトリでもサブフォルダ（`packages/foo` など）に `.git` を作れば、利用者がそこで `sigil` を実行したときに効いた。

- `project.Resolve` は git を呼ばず、カレントディレクトリから上へ `.git` を探す（5 章）。プロジェクトは必ずカレントディレクトリかその上になる。
- 上の階層をプロジェクトにさせる経路もない。プロジェクトの最上位の `.git` は読み取り専用でマウントしている（8 章）ので、コンテナから消せない。サブフォルダに `.git` を作ると、そこで実行したときのプロジェクトは狭くなる（安全側）。
- 信頼できないリポジトリの中で外部コマンドを動かさなくなる。sigil の環境（op run のあとはシークレットを含む）を git に渡すこともなくなる。
- `sigil commit` の `gitcommit.Inspect` は、git の最上位がプロジェクトの `Root` と一致することを別に確かめているので、`core.worktree` でずらしたリポジトリでは止まる（今までどおり）。
- シンボリックリンクの `.git` は、先が何であっても使わず、読み取り専用でもマウントしない（`HasGit` は `project.PlainGit` で、本物のフォルダか普通のファイルのときだけ）。docker（Docker Desktop）は `-v` のホスト側のリンクをたどるので、`<root>/.git` をマウントすると、リンク先（`~/.ssh`、`/` など）がコンテナから読めた。リンクはコンテナのコードがサブフォルダに作れ、そこで `sigil` を実行すると効いた（`/code-review` の指摘。実機で、リンク先の一時フォルダがマウントされることを確かめた）。git がリンクの `.git` を作ることはない。先のないリンクも使わないので、コンテナに先を消されても、プロジェクトが上に広がることはない。
- 最初に見つけた `.git` が自分のものでなければ、それより上は見ずにカレントディレクトリにする（git の `safe.directory` と同じ考え）。`/Users/Shared` や `/private/tmp` のような誰でも書けるフォルダに、ほかのユーザーが `.git` を置くと、その下で実行したときにフォルダ全体を書き込み可能でマウントさせられるため。
- `.git` を置いたフォルダ（最上位にする場所）も、`os.Lstat` で自分のものか確かめる。ハードリンクが複数ある `.git` ファイルも自分のものとみなさない。macOS ではほかのユーザーのファイルにもハードリンクを作れるので、`/Users/Shared/.git` として自分のファイル（`/private/tmp` の一時ファイルなど）へのハードリンクを置かれると、`.git` の持ち主の確かめだけでは通ってしまう。フォルダはハードリンクできず、ほかのユーザーが自分の持ち物のフォルダを作ることもできない。
- 最初に見つけた `.git` を使わなかったときは、その場所と理由（シンボリックリンク、ほかのユーザーのもの、など）を注意として出す。黙ってカレントディレクトリをプロジェクトにすると、サブフォルダごとにコンテナができたり、`sigil commit` が分かりにくいエラーになったりするため（`/code-review` の指摘）。パスはコンテナのコードが決められるので、`ui.Escape` で見える形に直す。
- 挙動の違い（受け入れる）: `core.worktree` を使った正当な構成では、`.git` のある場所がプロジェクトになる。`GIT_DIR` などの環境変数は見ない。`safe.directory` で git が失敗するリポジトリのサブフォルダでは、以前はサブフォルダがプロジェクトになったが、最上位になる。

### 表示の無害化: `ui.Sanitize`

- `ui.Escape` が見える形に直す文字（C0・DEL・C1、印字できない書式文字や区切り文字。U+202E、U+200B、U+2028、U+0085 など）を、改行・タブも含めてすべて取り除く。基準を `Escape` と 1 か所で共有し、ずれないようにする。
- 印字できる空白（U+00A0、U+3000 など）は `Escape` と同じく残す。

### テスト

- `runner.Exec`: `Stdin` が nil のとき子が端末の入力を読まないこと、`Env` が後ろに足されて勝つこと。
- `runner.Exec`: 失敗したときのエラーに `Env` の値が出ないこと。
- `docker.Client`: どの操作も `Stdin` を渡さないこと。`Create` は `SecretEnv` を `Env` で渡し、argv に値がないこと。
- `app`: `docker build` 以外の呼び出しに `Stdin` が渡らず、git を呼ばないこと。`docker build` には（演出あり・なしとも）渡ること。
- `project.Resolve`: サブフォルダ・`.git` の中から最上位を見つけること。`.git` ファイル、近いほうが勝つこと。`.git/config` の `core.worktree` や、ほかを指す `gitdir:` に左右されないこと。
- `ui.Sanitize`: U+202E・U+200B・U+2028・U+0085・改行・タブが消え、U+3000 や日本語が残ること。

## 25. 手動の git 操作の危険を知らせる（issue #20）

### 目的

`sigil commit`（17 章）は、作業ツリーから来た内容でホストのコマンドを動かさないよう、フックを止め、危険な構成を拒否する。しかし、利用者がホストで手動で `git add` / `git commit` / `git status` などを実行するときは、何も守られない。次の構成のプロジェクトでは、コンテナが書き換えたものがホストで実行・読み込みされる。

- `core.hooksPath` が作業ツリーの中（husky の `.husky/_` など）を指している → コンテナが仕込んだフックが、手動の `git commit` / `git push` でホストで動く。
- `include.path` / `includeIf.*.path` が作業ツリーの中のファイルを指している → コンテナが git の設定（`core.fsmonitor`、`core.sshCommand`、`gpg.program`、`credential.helper` など）を書き換え、ホストでコードを実行できる。
- `.git/hooks/` に実行できるフックがある → 中から作業ツリーのコード（`node_modules`、`.pre-commit-config.yaml` など）を呼ぶ形が多い。pre-commit（Python の道具）が入れるフックは、作業ツリーの設定を読んで、書かれたコマンドを実行する。
- サブモジュール（gitlink）がある → ホストの `git status` / `git add` が、サブモジュールの作業ツリーの中で子の git を起動する。その子が読む `sub/.git`（gitfile）と入れ子の設定はコンテナが書けるので、`filter.<x>.clean` などがホストで動く（17 章「拒否する条件」、git 2.56.1 で再現した）。
- git のフォルダそのものが作業ツリーの中にある（`.git` が gitfile で、`gitdir:` が作業ツリーの中を指す）→ 設定もフックもすべてコンテナが書ける。

`sigil` でコンテナに入るときに、これらを見つけたら注意を出す。止めはしない（ホストでの手動の操作は sigil の外のことなので）。

### やらないこと

- 手動の git 操作を止めたり、設定を書き換えたりはしない（知らせるだけ）。
- 作業ツリーの中をたどって、まだ追跡されていない入れ子の `.git` を探すことはしない（下の「受け入れるリスク」）。
- システムの設定（`/etc/gitconfig`、Homebrew の prefix の `etc/gitconfig`）と、`GIT_CONFIG_GLOBAL` などの環境変数で指定した設定は読まない。

### やってはいけないこと

- **ホストで git を呼ばない**。24 章で、プロジェクトの特定に git を使わないと決めた。`sigil` を実行するたびに、信頼できないリポジトリの中でホストの git を動かすことになるため。設定と index は、sigil が自分で読む（下の「考えた方法」）。
- 作業ツリーの中のファイルを開かない（見つけたら、パスを知らせるだけ）。中身はコンテナが決められ、`~/.ssh` などへのリンクにもされうるため。
- フックの中身を読まない（実行できるか、リンクかどうかを見るだけ）。

### 考えた方法

| 方法 | 採否 | 理由 |
|---|---|---|
| issue の案のとおり、`git rev-parse --git-path hooks` と `git config --show-origin --list` を呼ぶ | 採らない | 24 章の決定（ホストで git を呼ばない）に逆戻りする。sigil は常に `-c core.hooksPath=/dev/null` を付けて git を呼ぶので、`rev-parse --git-path hooks` は正しい答えを返さない（17 章の決定事項） |
| sigil が `.git/config`、全体の設定、`.git/index` を自分で読む | **採る** | 読むのは、コンテナからは読み取り専用のもの（`.git`、8 章）と、作業ツリーの外にある利用者の設定だけなので、中身は信頼できる。git がなくても動き、プロセスも起動しない。git の解釈とずれる余地は、分からないときは注意を出す側に倒して補う |

### 読むもの

コードは新しいパッケージ `internal/gitwarn` に置く。`gitcommit` の、パスが作業ツリーの中かを判定する処理（`inWorktree`・`lexWithin`・`resolve`・`absFrom`）は、共通のパッケージ `internal/gitpath` に移し、`sigil commit` と同じ規則を使う。

1. **git のフォルダ**。`project.PlainGit(Root)` が偽なら（`.git` がない・シンボリックリンク）、何もしない。
   - `.git` がフォルダなら、git のフォルダと共通のフォルダ（`commondir`）はどちらも `<Root>/.git`。
   - `.git` が普通のファイル（gitfile）なら、`gitdir: <path>` の行を読む（相対パスは Root から）。git のフォルダに `commondir` のファイルがあれば、そこから共通のフォルダを求める（相対パスは git のフォルダから）。どちらかが作業ツリーの中（`<Root>/.git` の外）なら「git のフォルダが作業ツリーの中にあります」と注意を出し、それ以上は調べない（設定もフックもコンテナが書けるので、ほかの注意は意味がない）。`gitdir:` の行が読めないときは「git のフォルダを確かめられませんでした」と注意を出す。
2. **設定ファイル**。git と同じ順に読む: 全体（`$XDG_CONFIG_HOME/git/config`、既定は `~/.config/git/config`。次に `~/.gitconfig`）→ リポジトリ（`<共通のフォルダ>/config`）→ worktree（`<git のフォルダ>/config.worktree`。git は `extensions.worktreeConfig` が真のときだけ読むが、常に読む）。`include` / `includeIf` は、書かれた位置でその場に展開して読む。
3. **index**。`<git のフォルダ>/index`。

ファイルは、普通のファイルだけを読む。`os.Lstat` で普通のファイルと確かめてから、`O_RDONLY|O_NONBLOCK|O_NOFOLLOW` で開き、開いたものを `Fstat` で確かめ直す（FIFO やデバイスで止まらないように。調べたあとに差し替えられても、開いたものを確かめる）。ただし全体の設定（`~/.gitconfig` など）は、dotfiles の管理でリンクにすることが多いので、リンクをたどって開き、たどった先を `Fstat` で確かめる。設定は 1MiB を上限にする。index は大きさの上限を付けず、先頭から `bufio` で順に読み、見つけた時点でやめる（大きなリポジトリでは遅くなるだけで、メモリは使わない。実機で時間を測る）。読めないファイル（権限など）は「確かめられませんでした」として注意を出す。ないファイルは飛ばす。gitfile の `gitdir:` は、git と同じく最初の行だけを読み、末尾の改行と空白を除く。

### 設定の読み方

小さな読み込み処理を自前で書く。対象は `[core] hooksPath`、`[include] path`、`[includeIf "<条件>"] path`、`[extensions] objectFormat` だけで、ほかのキーは読み飛ばす。

- `$XDG_CONFIG_HOME` が空なら、git と同じく `~/.config` を使う。
- 書式は git に合わせる。区切り `[section]`・`[section "sub"]`・古い形の `[section.sub]`。セクション名とキー名は大文字小文字を区別しない。`#` / `;` から行末はコメント（引用符の外）。値の引用符 `"`、エスケープ `\"` `\\` `\n` `\t` `\b`、行末の `\` による続き。
- 読めない行があれば「<ファイル> を git の設定として読めませんでした」と注意を出し、そのファイルの残りは読まない（分からないときは注意する側に倒す）。
- **include**。値の先頭の `~/` はホーム、相対パスは書かれたファイルのあるフォルダから解決する。見かけのパスと、リンクを解いたパスのどちらかが作業ツリーの中（`.git` の外）なら、ファイルがまだなくても注意を出す（のちに作られると読み込まれるため。17 章と同じ）。作業ツリーの中のファイルは開かない。外のファイルは、あれば読み、その中の include もたどる（深さは git と同じく 10 まで。今たどっている include の連なりにすでにあるファイルは読まない（循環を止める）。連なりの外では、git と同じく、2 回 include されたファイルは 2 回読み、後の値が前を上書きする。同じファイルを何度も include する形で読む量が指数的に増えないよう、1 回に読む設定ファイルは 100 個までにし、超えたら「確かめられませんでした」を出して打ち切る。同じ場所・同じ理由の「確かめられませんでした」は 1 つにまとめる）。`includeIf` の条件（`gitdir:`、`onbranch:` など）は評価せず、常に当てはまるものとして扱う（注意が出すぎることはあっても、見逃さない）。
- **`core.hooksPath`**。展開した順で最後の値を使う。先頭の `~/` はホーム、相対パスと空の値は Root から解決する（git は作業ツリーの最上位でフックを実行するため。17 章と同じ。`~user/` と `%(prefix)/` は対応せず、そのまま相対パスとして扱う）。全体の設定に相対パス（`.githooks` など）があると、どのリポジトリでも作業ツリーの中を指すので、全体の設定も読む。

### 判定

| 見つけたもの | 条件 | 注意の文 |
|---|---|---|
| フックの場所 | `core.hooksPath` を解決した場所が作業ツリーの中（`.git` の外） | `core.hooksPath が作業ツリーの中（<パス>）を指しています` |
| 読み込まれる設定 | include の先が作業ツリーの中（`.git` の外） | `作業ツリーの中のファイル（<パス>）が git の設定として読み込まれます` |
| `.git/hooks` のリンク | `core.hooksPath` がない（または `<共通のフォルダ>/hooks` を指す）とき、`<共通のフォルダ>/hooks` そのものが、リンクを解くと作業ツリーの中にある（フックがまだなくても） | `.git/hooks が作業ツリーの中（<パス>）へのリンクです。そこに置かれたフックがホストの git で実行されます` |
| `.git` のフック | `core.hooksPath` がない（または `<共通のフォルダ>/hooks` を指す）とき、`<共通のフォルダ>/hooks` に、githooks(5) の名前（`pre-commit`、`commit-msg`、`pre-push`、`post-checkout` など）のファイルがあり、実行できる普通のファイルか、シンボリックリンクである。`.sample` は数えない。`core.hooksPath` が作業ツリーの外（利用者の全体のフックなど）を指すときは調べない（利用者が入れたもの） | `.git/hooks/<名前> がホストの git で実行されます（作業ツリーのファイルを使うことが多い）` |
| サブモジュール | index に mode 160000 のエントリーがある | `サブモジュール（<パス>）があります` |
| git のフォルダ | 「読むもの」の 1 | `git のフォルダが作業ツリーの中（<パス>）にあります` |
| コンテナが書ける `.git` | 既存のコンテナが `.git` なしで作られていて（ラベル `sigil.git=0`）、今は `.git` がある | `.git はこのコンテナの作成後にでき、コンテナから書き換えられます。中身（config・hooks）を確かめてから、sigil stop で作り直してください` |

- **コンテナが書ける `.git`**。8 章の `.git` の読み取り専用のマウントは、作成時に `.git` があったときだけ付く。`.git` なしで作ったコンテナでは、あとから最上位にできた `.git` は（コンテナが作っても、利用者がホストで `git init` しても）すべてコンテナが書けるので、`core.fsmonitor` を書けば、ホストの `git status` だけでコードが動く。作成時に `--label sigil.git=1|0` を付け、`docker ps` で今までのラベルと一緒に読む（docker の呼び出しは増えない）。ラベルのない既存のコンテナ（この変更より前に作ったもの）は、`.git` があれば `docker inspect` でマウントを読み、`<コンテナ内パス>/.git` の読み取り専用のマウントがなければ同じ注意を出す。この注意は、記録と関係なく毎回出す（作り直すまで危険が続き、作り直しで消えるため）。layout の版は上げない（ラベルが増えるだけで、マウントの配置は変わらないため）。
- 注意の文は 1 つの関数で組み立て、ほかの場所から直接出さない。コンテナが決められる部分（`core.hooksPath` と include の値、サブモジュールのパス、`gitdir:` の値）はどれも `ui.EscapeLine` を通し、200 文字を超えたら切って `…` を付ける。改行で偽の `sigil:` の行を作られないように、また長いパスで画面を埋められないように。パスは Root からの相対パスにする（外なら絶対パス）。
- サブモジュールは最初の 1 つだけを出す（多いと長くなるので）。
- HEAD の tree ではなく index で調べるのは、tree のオブジェクトは圧縮され、パックにも入るので、標準ライブラリだけで読むのが重いため。ホストの `git status` / `git add` がサブモジュールの中で子の git を起動するかどうかは index で決まるので、こちらのほうが実態に近い（HEAD にはなく、add 済みのものも見つかる）。

### index の読み方

- 先頭の `DIRC`、版（2・3・4）、エントリーの数を読む。ほかの版や形が壊れているときは「サブモジュールの有無を確かめられませんでした」と注意を出す。
- 各エントリーの mode（先頭から 24 バイト目の 4 バイト）の種別（`mode & 0170000`）が `0160000` なら、そのパスを見つけたものとして終える。
- エントリーの数のぶん読む前にファイルが終わったら、壊れたものとして扱う（数を偽っても、ファイルの大きさで止まる）。
- オブジェクト ID の長さは、リポジトリの設定の `extensions.objectFormat` が `sha256` なら 32 バイト、それ以外は 20 バイト。
- 版 2・3 は、パスのあとに NUL を 1〜8 バイト置いて 8 バイトにそろえる。版 3 以上で拡張フラグが立っていれば、フラグが 2 バイト増える。版 4 は、前のパスから削る長さ（可変長の数）と、NUL で終わる残りのパスで、そろえはない。
- エントリーをすべて読んでも見つからず、拡張の `link`（split index）があれば、共有の index（`sharedindex.<id>`）にエントリーがあるので、「サブモジュールの有無を確かめられませんでした」と注意を出す。sparse index のフォルダのエントリー（mode 040000）は数えない（cone の外では、git はサブモジュールの中に入らないため）。

### 注意の出し方

- **出す場所**: `enter`（引数なし、`sigil <command...>`、`sigil -- ...`、`sigil check`）だけ。`stop`・`purge`・`commit`・`build`・`ls` では出さない（`commit` は自分で拒否する）。`op run` から起動し直された側（`SIGIL_INNER`）では出さない（二重に出さないため）。
- **いつ出すか**: コンテナを作るときは必ず出す。既存のコンテナに入るときは、見つけたものが前回と違うときだけ出す。見つけたものの文を並べたもののハッシュを `$XDG_STATE_HOME/sigil/gitwarn/<Key>` に記録する（承認記録と同じく、コンテナからは見えない場所。フォルダは 0700、ファイルは 0600）。何も見つからなければ記録を消す（のちにまた見つかったら出すため）。記録に失敗しても止めない（次も出るだけ）。
- **コンテナが書ける `.git` のとき**: その注意だけを出し、ほかは調べない（`.git` の中身を信じて読まない。コンテナが書いた `.git/config` の include で、ホストのファイル（`~/.ssh` など）を開かされたり、巨大な index で毎回待たされたりしないため）。確かめられないときも同じ。記録には触れない（作り直したあと、改めて調べて出すため）。
- **形**: 標準エラーに出す。演出（魔法陣やスピナー）を始める前に出す。

```
sigil: 注意: ホストで手動の git 操作をすると、コンテナが書き換えたものがホストで動くおそれがあります
sigil:   - core.hooksPath が作業ツリーの中（.husky/_）を指しています
sigil:   - .git/hooks/pre-commit がホストの git で実行されます（作業ツリーのファイルを使うことが多い）
sigil:   コミットは sigil commit で行ってください（フックはコンテナで実行されます）
```

- 案内は、見つけたものによって変える。フックの場所と `.git` のフックだけなら、上のとおり `sigil commit` を勧める。読み込まれる設定・サブモジュール・git のフォルダ・コンテナが書ける `.git` があれば、`sigil commit` も対応していないので、「ホストで git を使う前に、<パス> の中身を確かめてください（sigil commit も対応していません）」とする。
- 「確かめられませんでした」は、案内を変えない（確かめられなかっただけで、`sigil commit` が使えないとは限らない。「対応していません」と出すと、手動のコミットに流れかねないため）。

### 受け入れるリスク

- 知らせるだけで、手動の git 操作は止めない。
- コンテナが新しく作った、まだ追跡されていない入れ子のリポジトリ（`sub/.git`）は見つけない。作業ツリーを毎回たどるのは重いため。ホストの `git status` は追跡されていない入れ子のリポジトリの中で git を起動しないが、手動で `git add -A` すると gitlink として index に入り、次の `sigil` から注意が出る。
- `sigil commit` は、docker がない・コンテナがない・docker に問い合わせられないときは、`.git` がコンテナから書けるかを確かめずに進める（17 章「拒否する条件」）。`sigil stop` で消したコンテナが、`.git` を書けたあいだに書いたものも見つけない。
- コンテナが書ける `.git` は、作り直すまで注意が出るが、作り直したあとは出ない。そのあいだにコンテナが書いた `.git/config` や `.git/hooks` は残るので、注意の文で、作り直す前に中身を確かめるよう案内する。
- `.git/config` と全体の設定にある、コマンドを実行するキー（`core.fsmonitor`、`core.sshCommand`、`core.pager`、`gpg.program`、`credential.helper`、`filter.*.clean` / `smudge` / `process`、`diff.*.textconv` など）は調べない。`.git` はコンテナから書けないので、これらは利用者（とその道具）が書いたもの。コンテナは作業ツリーの `.gitattributes` で、どのファイルに利用者の filter や textconv を使わせるかを選べるが、動くのは利用者が入れたコマンドだけ（17 章で `git add` の filter を許したのと同じ考え）。`core.worktree` も利用者が書いたもので、コンテナからは変えられない。
- linked worktree（`.git` が外の `gitdir:` を指す gitfile）の共通のフォルダは、本体のリポジトリの `.git` の中にある。本体も sigil のプロジェクトなら、そこでも `.git` は読み取り専用なので、コンテナからは書けない。
- 既存のコンテナでは、見つけたものが前回と同じなら注意を出さない。`.husky/_` の中身だけが書き換えられても、文が変わらないので出ない（危険の種類と場所は変わっていないため。出す頻度は利用者の判断）。記録のハッシュには、見つけたものの文だけを入れる。
- 調べてから、利用者が git を実行するまでのあいだに変わることはある。注意は助言で、守りではない。
- システムの設定と、環境変数（`GIT_CONFIG_GLOBAL` など）で指定した設定は読まない。利用者のシェルでこれらを設定していると、注意が実際の git の挙動とずれることがある。`includeIf` の条件は評価しないので、当てはまらない include でも注意が出ることがある。
- 自前の読み込み処理は git の解釈とずれうる。読めないときは注意を出す側に倒す。テストでは、本物の git（`git rev-parse --git-path hooks`、`git config --show-origin --list`）の答えと、sigil の判定を比べる（テストの中だけで git を呼ぶ）。

### テスト（13 章に足す）

- 設定の読み込み: セクションの 3 つの形、大文字小文字、コメント、引用符とエスケープ、行末の `\`（CRLF のファイルを含む）、読めない行。本物の git（`git config --file --list`）の答えと一致する。
- `core.hooksPath`: 作業ツリーの中（相対・絶対・`~/`・空の値）→ 注意、`.git/hooks`・作業ツリーの外・`/dev/null` → なし。全体の設定の相対パス → 注意。後の設定が前を上書きする。
- include: 作業ツリーの中（ファイルがない場合を含む）、リンクを解くと中になる外のパス、外のファイルの中の include（入れ子）、`includeIf`、循環と深さの上限。作業ツリーの中のファイルを開かないこと。
- `.git/hooks`: 実行できるフック・リンク → 注意、`.sample`・実行できない・githooks(5) にない名前 → なし。`core.hooksPath` が外を指すと調べない。`.git/hooks` そのものが作業ツリーへのリンク → フックがなくても注意。
- 同じファイルを 2 回 include したとき、後の `core.hooksPath` が勝つ（本物の git の答えと一致する）。
- index: 本物の git でテストの中で作ったもの（版 2・3・4、sha256、サブモジュールあり・なし）。壊れた index、知らない版、`link` の拡張 → 確かめられない注意。index がない → なし。
- gitfile: 作業ツリーの中を指す `gitdir:` → 注意。外の `gitdir:` と `commondir`（linked worktree）を正しくたどる。`gitdir:` の行が複数あっても最初だけを使う。
- ファイルの開き方: FIFO・デバイス・作業ツリーの外を指すリンクで止まらず、開かない（全体の設定のリンクは、先が普通のファイルなら読む）。index のエントリーの数を偽っても、ファイルの終わりで止まる。
- コンテナが書ける `.git`: ラベル `sigil.git=0` で今は `.git` がある → 記録と関係なく毎回注意。`sigil.git=1` → なし。ラベルがなく、`docker inspect` で `.git` の読み取り専用のマウントがない → 注意。作成時の `docker run` に正しいラベルが付く。書ける（か確かめられない）ときは、ほかの注意を出さない。
- `sigil commit`: ラベル `0`、古いコンテナで読み取り専用のマウントがない、マウントを読めない → git を 1 回も呼ばずに拒否し、コミットしない。ラベル `1`・コンテナがない・docker がない → 今までどおりコミットできる。
- 「確かめられませんでした」だけでは、`sigil commit` を勧める案内のまま。
- 本物の git との比較: いくつかの構成で、`git rev-parse --git-path hooks` / `git config --show-origin --list` の答えと sigil の判定が一致する（テストの中だけで git を呼ぶ）。
- 注意の文: 200 文字を超えるパスが切られる。
- 出し方: 作成時は必ず出す、既存で同じなら出さない、変われば出す、なくなれば記録を消す。`SIGIL_INNER` と `stop` などでは出さない。どれもなければ何も出ない。パスの改行・ESC がエスケープされる。
- git を呼ばないこと（偽物の Runner に git の呼び出しがない）。

### 実機での検証（14 章に足す）

一時フォルダのテスト用プロジェクトと `sigil:dev-test` で確かめる（`PATH=/usr/local/bin:/usr/bin:/bin` を付ける）。

- husky と同じ形（`core.hooksPath=.husky/_`）→ 作成時に注意が出る。2 回目は出ない。`git config --unset core.hooksPath` のあとは出ず、記録が消える。
- `[include] path = ../x.gitconfig`（ファイルなし）→ 注意。
- pre-commit と同じ形の `.git/hooks/pre-commit` → 注意。
- 一時フォルダの別のリポジトリを `git submodule add` したもの → 注意。
- どれもない `git init` 直後のリポジトリ → 何も出ない。
- `.git` のないフォルダでコンテナを作り、ホストで `git init` したあとに `sigil` → コンテナが書ける `.git` の注意が毎回出る。`sigil stop` のあとは出ない。
- 大きめのリポジトリ（index が数十 MB）で、注意の確かめにかかる時間を測って報告する。

### README

「コミットと push（sigil commit）」の下に「ホストで手動の git 操作をするときの注意」を足す: 注意の例、見つけるものとホストで起きることの表、出す頻度、`sigil commit` を使えるときと使えないときの案内、git を実行しないことと読む設定の範囲。

## 26. プロジェクトごとのネットワーク（issue #40）

### 目的

21〜23 章でボリュームをプロジェクトごとにしたが、すべてのコンテナが docker の既定の bridge にあり、コンテナ同士の通信が許されていた。プロジェクト A のコードは、B のコンテナが `0.0.0.0` で待ち受けているもの（認証のない開発サーバー・DB、`node --inspect=0.0.0.0` などのデバッガ、MCP サーバー）に接続でき、B のデータを読み書きしたり、B の中でコードを実行したりできた。コンテナをプロジェクトごとのユーザー定義ネットワークに入れ、この経路を塞ぐ。

### 実機で確かめたこと（Docker Desktop 4.x、Engine 29.9.3、iptables）

一時的なコンテナとネットワーク（`nettest40-*`）で確かめ、片付けた。

| 接続元 → 接続先 | 公開していないポート | `-p 127.0.0.1:...` で公開したポート |
|---|---|---|
| 既定の bridge → 同じ既定の bridge | 届く（issue の問題） | 届く |
| ユーザー定義のネットワーク → 別のユーザー定義のネットワーク | **届かない** | 届く（コンテナの IP とポートに直接） |
| ユーザー定義のネットワーク → 既定の bridge | **届かない** | 届く |
| どこからでも → `host.docker.internal:<公開したポート>`（`192.168.65.254` も同じ） | — | 届く |
| 自分のネットワークのゲートウェイの IP → 公開したポート | — | 届かない |

- ネットワークを分ければ、**公開していないポートは塞げる**。
- **公開したポートは、ネットワークを分けても、ほかのプロジェクトのコンテナから届く**。Engine 28 以降は公開したポートへの直接の通信を許す規則が入り、さらに Docker Desktop では `host.docker.internal` がホストの `127.0.0.1` に届くため。ネットワークに `com.docker.network.bridge.enable_icc=false` を付けても、公開したポートは届いた（公開していないポートは付けなくても届かない）ので、付けない。
- `docker network create` は、同じ名前があると失敗する（`docker volume create` と違う）。
- `docker network rm` は、動いているコンテナがつながっていれば断られるが、**停止中のコンテナだけなら消せてしまう**。消されたネットワークを指す停止中のコンテナは、同じ名前で作り直しても `docker start` できない（ネットワークを ID で覚えているため）。

### やらないこと

- 公開したポートへの、ほかのプロジェクトからの通信を塞ぐこと。`--add-host host.docker.internal:...` で名前を潰しても IP で届くので、防御にならない。ホストへの通信を塞ぐには Docker Desktop 側の機能（Enhanced Container Isolation など）が要り、sigil では扱えない。受け入れるリスクに書き、README で知らせる。
- `--internal`。外への通信（パッケージの取得など）ができなくなる。
- sigil 以外のコンテナ（docker compose のものなど）を分けること。sigil のコンテナは既定の bridge から出るので、それらの公開していないポートにも届かなくなる。

### ネットワーク

- 名前: `<コンテナ名>-net`。コンテナ名（5 章）は `[A-Za-z0-9_.-]` だけで、`-` を含むので、ネットワークの ID の前方一致と取り違えない（`docker network inspect` は ID の前方一致も受け付ける）。
- ドライバ: `bridge`（明示する）。オプションは付けない。
- ラベル: `sigil.project=<プロジェクトのホスト側パス>`（ボリュームと同じ。値は argv の 1 要素として渡る）。
- `docker run` に `--network <コンテナ名>-net` を付ける。`-p 127.0.0.1:...` の公開と、名前の解決・外への通信は今までどおり動く。
- ラベルは事故（名前の衝突、手で作ったもの）を防ぐためのもので、敵対者に対する認証ではない。ネットワークを作ったり、ラベルを付けたり、コンテナをつないだりできるのは docker のソケットを持つホストの主体だけで、コンテナには docker のソケットを渡さない（8 章）。
- 1 つのネットワークには、そのプロジェクトのコンテナが 1 つだけいる。docker の組み込みの DNS はネットワークの中だけで名前を解決するので、ほかのプロジェクトのコンテナの名前は引けない（`--hostname sigil` がどのコンテナでも同じでも、互いに解決されない）。IPv6 は付けない（既定で無効）。

### 作るとき

`docker run` の直前、21 章の `EnsureVolumes` のすぐあとに行う（承認・`op run`・キーチェーンのあと。承認を断ったプロジェクトのネットワークを残さない）。

1. あるかどうか: `docker network ls --filter name=<名前> --format '{{.Name}}'` の出力に、`<名前>` と完全に一致する行があるか（21 章のボリュームと同じ）。失敗したら「docker に接続できません」で終了する。
2. なければ `docker network create --driver bridge --label sigil.project=<パス> <名前>`。失敗したら、1 をもう一度行い、あれば 3 へ進む（2 つのペインが同時に作ると、片方の `create` は「already exists」で失敗するため）。それでもなければ、docker の標準エラー（アドレスの枠を使い切ったなど）を添えてエラーで終了する。成功するまで docker の標準エラーはためておき、3 へ進むときは捨てる（成り行きの「already exists」を見せないため）。
3. ラベルを読む: `docker network inspect --format '{{json .Labels}}' <名前>` を `encoding/json` で読み、`sigil.project` の値が `<パス>` とバイトの完全一致かを比べる。
- 1・3 で docker に問い合わせられない・ラベルを読めないときは、ボリュームと同じ「領域の様子を確かめられません」で終了する。2 で作れないときだけ「領域の結界を張れません」（ネットワークやアドレスの枠の問題だと分かるように）。
4. 一致しなければ（ラベルがない場合を含む）、エラーで終了し、コンテナを作らない。sigil が作っていないネットワークや、別のプロジェクトのネットワークにつながないため（別のプロジェクトのネットワークにつなぐと、そのコンテナと同じネットワークに入り、公開していないポートに届く）。
   ```
   sigil: 領域の結界が別のものと混ざっています
          ネットワーク <名前> は、このプロジェクトのために sigil が作ったものではありません。docker network inspect で確かめてから docker network rm で消してください
   ```

### 消すとき

ネットワークには中身がなく、作り直しても失うものがない。いっぽう Docker Desktop が割り当てるアドレスの枠には限りがあり（既定でおよそ 30 個）、ボリュームのようにプロジェクトの数だけ残すと、作れなくなる。そこで `sigil stop` でも消す。

`sigil stop` はコンテナを消したあと（コンテナがなかったときも）、`sigil purge` は確認に `y` と答えてコンテナとボリュームを消したあと（消すものがなかったときも）に、次を行う。

1. 1 と 3 と同じ方法で、ネットワークがあり、ラベルが `<パス>` と完全一致するかを確かめる。なければ何もしない。ラベルが違えば消さない（`sigil purge` では警告する）。
2. つながっているコンテナがないかを、`docker ps -a --filter network=<名前> --format '{{.Networks}}'` で確かめる。各行をカンマで分け、`<名前>` と**完全に一致**するものが 1 つでもあれば消さない（停止中のコンテナがつながったネットワークを消すと、そのコンテナを起動できなくなるため。別のペインが作ったばかりのコンテナなども含む）。`network=` の絞り込みが部分一致でも、コンテナ名が互いの接頭辞になる（`sigil-foo` と `sigil-foo-1a2b3c4d`）ときに、ネットワークがいつまでも消えないことがないよう、Go の側で比べる。`docker ps` が失敗したら消さない。
3. `docker network rm <名前>`（`-f` は付けない）。
- 失敗しても（確かめられない・つながっているコンテナがある・`network rm` の失敗）、`sigil stop` は黙って終了コード 0（stop の目的は果たしている。次に作るときに使えるかを確かめ直す）。`sigil purge` は「注意: ネットワーク <名前> を消せませんでした。docker network inspect で、つながっているコンテナを確かめてください」と出して終了コード 0（残ったネットワークはアドレスの枠を使い続けるので、気づけるように）。docker の標準エラーは捨てる。
- `sigil purge` でボリュームを消せずに止まるときも、コンテナを消したあとなので、ネットワークは消してからエラーにする。
- 確認の一覧（21 章 `sigil purge` の 3）には、ネットワークを出さない（中身がなく、消しても失うものがないため）。

### 既存のコンテナ

- 入る前（停止中なら起動する前）と、`sigil commit` がフックを実行する前に、`docker ps` で一緒に読んだ `{{.Networks}}` が `<コンテナ名>-net` と完全に一致するかを確かめる（docker の呼び出しは増えない）。違えば（既定の bridge にもつながれた、`docker network connect` されたなど）入らずに、作り直しを案内する。layout 6 で作ったコンテナでも、ホストでつなぎ替えられると、公開していないポートに互いに届くため。停止中のコンテナでも `{{.Networks}}` が出ることを実機で確かめた。
   ```
   sigil: 領域の結界が乱れています
          <コンテナ名> は、このプロジェクトのネットワーク <コンテナ名>-net 以外にもつながっています（<ネットワークの一覧>）。sigil stop してから、もう一度実行してください
   ```
- `sigil.layout` を `6` に上げる。既存のコンテナはネットワークを替えられない（`docker network connect` / `disconnect` で替えることもできるが、作り直しの仕組みがすでにあるので経路を増やさない）。9 章のとおり、`sigil stop` してから作り直してもらう。
- 停止中のコンテナだけがつながったネットワークは、`docker network prune` などで消されうる（docker は使われていないとみなす）。消されていると `docker start` が失敗する。起動に失敗したときにネットワークがなければ、「<コンテナ名> の結界（ネットワーク <名前>）が消されています。sigil stop してから、もう一度実行してください」と案内する（あるかを確かめられないときは、今までの起動の失敗の文）。

### 受け入れるリスク

- **公開したポート（`.sigil` の `ports`）は、ほかのプロジェクトのコンテナから届く**（上の表）。公開するサービスは、認証を付けるか、使うときだけ公開する。承認の画面（`ports` があるとき）に固定の文で知らせ、README にも書く:
  ```
  門は、ほかのプロジェクトの領域からも届きます。認証のないサービスは、使うときだけ開いてください。
  ```
- プロジェクトごとにサブネット（`172.x` など）を使うので、既定の bridge だけのときより、会社の VPN などのアドレスと重なりうる範囲が増える。重なったら Docker Desktop の設定（アドレスの枠）で変える。README に一言書く。
- コンテナの外（ホスト）の `127.0.0.1` で待ち受けているもの（ホストで動かした開発サーバーなど）にも、`host.docker.internal` から届く。sigil の前からある性質で、この変更では変わらない。README に書く。
- 移行のあいだ、layout 5 の古いコンテナが残っていれば、それらは既定の bridge のままで、互いに届く。
- 確かめてから `docker run` までのあいだに、別のペインの `sigil stop` がネットワークを消すと、`docker run` は「network not found」で失敗する。作り直しの案内に従えばよい。`sigil stop` の 2 と 3 のあいだに別のペインがコンテナを作っても、動いていれば docker が断る（作ってから起動するまでのごく短いあいだだけは消しうるが、そのときも起動の失敗として見え、作り直せる）。

### テスト（13 章に足す）

- `docker run` の引数に `--network <コンテナ名>-net` がある。`sigil.layout=6`。
- 既存のコンテナ: `{{.Networks}}` が `<コンテナ名>-net` だけなら入る。既定の bridge・ほかのネットワーク・空なら入らず、停止中なら起動しない。`sigil commit` もフックを実行しない。
- 承認の画面: `ports` があるときだけ、公開したポートの注意が出る（Plain の文面は golden テストで固定）。
- ネットワークの準備: ないときは `--driver bridge --label sigil.project=<パス>` 付きで作る（パスにカンマ・`=`・空白・改行を含む場合も argv の 1 要素）。ラベルが一致すれば作らずに使う。ラベルが違う・ない・末尾の空白だけが違うときはエラーで、`docker run` を呼ばない。`network ls` の失敗でコンテナを作らない。部分一致の名前をあるとみなさない。`create` が失敗しても、確かめ直してあり、ラベルが合えば進む。なければ docker の標準エラーを添えてエラー。
- `sigil stop`: コンテナを消したあとにネットワークを消す。ラベルが違う・ない・末尾の空白だけ違う、つながっているコンテナがある（停止中を含む。ネットワーク名は完全一致で比べる）、確かめられない、ネットワークがないときは消さない。`network rm` の失敗でも終了コード 0。コンテナがないときも消す。
- `sigil purge`: `y` でネットワークも消す。`n`・端末なしでは消さない。ラベルの違うネットワークは消さずに警告する。
- ボリュームとネットワークのラベルの読み取りは同じ処理（`docker <volume|network> inspect`）を使う。

### 実機での検証（14 章に足す）

一時フォルダのテスト用プロジェクト A・B と `sigil:dev-test` で確かめる（`PATH=/usr/local/bin:/usr/bin:/bin` を付ける）。

1. A・B に入る。`docker network inspect` で、それぞれ `<コンテナ名>-net` にいて、ラベルが付いている。既定の bridge にはいない。`docker network inspect --format '{{.EnableIPv6}}'` が `false`。
2. B で `python3 -m http.server 9090 --bind 0.0.0.0` を動かし、A から B の IP の 9090 に届かない。B に入ったまま外（`proxy.golang.org` など）に届く。
3. B の `.sigil` で公開したポートには、A から届く（受け入れるリスクの確認）。
4. A で `sigil stop` → A のネットワークが消え、B のものは残る。もう一度入ると作り直される。
5. ラベルのない `docker network create <A のコンテナ名>-net` を作ってから A に入ると、エラーでコンテナが作られない（確かめたら消す）。
6. A で `sigil purge` → `y` でネットワークも消える。
7. layout 5 のコンテナがあるプロジェクトで入ると、作り直しの案内が出る。
8. 動いている A を `docker network connect bridge` でつないでから入ると、作り直しの案内が出て入らない（確かめたら `sigil stop`）。

### README

- 移行: すべてのプロジェクトで `sigil stop` してから入り直すこと。
- 公開したポートはほかのプロジェクトのコンテナから届くこと、ホストの `127.0.0.1` にも `host.docker.internal` から届くこと。
- `sigil stop` でネットワークも消えること（中身はないので困らない）。
- サブネットが VPN などと重なったときの直し方（Docker Desktop のアドレスの枠）。

## 27. Claude Code のステータスライン（issue #46）

### 目的

コンテナの Claude Code でも、ステータスライン（`statusLine`）を出す。ホストの設定は `~/.claude/settings.json` にあり、22 章で `~/.claude` をプロジェクトごとにしたので、コンテナには届かない。全プロジェクトで共通にするので、神託（22 章）の `managed-settings.json` で配る。

表示するもの（ホストの設定から、現在の位置（`📁root` / `📁<フォルダ>` と相対パス）を除いたもの）。見た目（色・アイコン・区切り・ゲージ）は、利用者がホストで使っているステータスラインに合わせる:

| 項目 | Claude Code が標準入力に渡す JSON | 表示 | 色 |
|---|---|---|---|
| コンテナの目印（先頭） | （使わない。固定の文字） | `🐳 sigil` | 太字の明るい青（1;94）。DIM の外 |
| プロジェクト名 | `workspace.project_dir` の最後の段 | `proj` | シアン（96） |
| モデル | `model.display_name` | `🤖Opus 5.5` | 緑（92） |
| Claude Code の版 | `version` | `🔖v2.1.337` | マゼンタ（95） |
| 5 時間のリミットの使用量 | `rate_limits.five_hour.used_percentage` | `SES ▰▰▱▱▱▱▱▱▱▱ 24%` | 下 |
| 週間のリミットの使用量 | `rate_limits.seven_day.used_percentage` | `WK ▰▰▰▰▱▱▱▱▱▱ 41%` | 下 |

- 項目の区切りは ` | `、リミットどうしの区切りは ` · `（どちらも暗い灰色（90））。目印より後ろの全体を DIM（2）で囲む。
- 先頭のコンテナの目印は、ホストの行と見分けるためのもの。ほかの項目をホストと同じ見た目にしたので、目印がないと、いまホストとコンテナのどちらの Claude Code にいるのか分かりにくい。ホストの行にない色で、DIM の外に置いて暗くしない。ほかの項目が 1 つもないときは、目印も出さない（行を出さない）。
- リミットのゲージは 10 段で、段の数は使用量を四捨五入する（`(n+5)/10`）。色は橙（33）、50% 以上で先頭に `⚠️ `、80% 以上で `🔥 ` を付けて赤（91）。
- 例（色を除く）: `🐳 sigil | proj | 🤖Opus 5.5 | 🔖v2.1.337 | SES ▰▰▱▱▱▱▱▱▱▱ 24% · WK ▰▰▰▰▱▱▱▱▱▱ 41%`
- ホストとの違い: % の数字は切り捨てる（ホストは四捨五入。下の「sigil-check statusline」）。モデル名を縮める規則（`Claude 3.5 Sonnet` → `3.5S`）は、今のモデル名に当てはまらないので入れず、15 文字で切るところだけ合わせる（切ったときは `…` を付ける）。

### 確かめたこと

- 神託の `managed-settings.json` の `statusLine` は、コンテナの Claude Code（2.1.337）で効く（実機）。`workspace.project_dir`・`model.display_name`・`version` が入ることも実機で確かめた。
- 公式の資料（code.claude.com/docs/en/statusline）より:
  - `rate_limits` は、Pro / Max / Ultra のサブスクリプション（またはゲートウェイ）のときだけ、それもセッションで最初の応答のあとに入る。`five_hour` と `seven_day` は、片方だけないこともある。`used_percentage` は 0〜100 の数値。
  - 終了コードが 0 でないとき、出力が空のときは、ステータスラインが空になる。
  - フォルダの信頼の確認に答えるまでは、ステータスラインは空のまま。
  - `disableAllHooks` や `allowManagedHooksOnly` のときも、管理用の設定の `statusLine` だけは動く。

### 考えた方法

| 方法 | 結果 |
|---|---|
| **sigil-check にサブコマンド `statusline` を足し、神託から `/usr/local/bin/sigil-check statusline` を呼ぶ** | 採る（利用者の判断）。sigil-check はすでに多段ビルドで root 所有の `/usr/local/bin` に置かれ、ソースも埋め込まれているので、Dockerfile も sigil 本体も変えずに済む。表示の無害化に `clean`（11 章）をそのまま使え、テストが書ける。`jq` に頼らない |
| sigil-check とは別のプログラムにする | 採らない。多段ビルドの段と埋め込むソースが増えるだけで、守れるものは変わらない |
| 神託にシェルスクリプトを置いて呼ぶ（`/etc/claude-code/statusline.sh`） | 採らない。読み取り専用なので書き換えられないが、無害化を利用者のスクリプトに任せることになり、テストもできない。利用者が自分で書くことは止めない |

### やってはいけないこと

- プロジェクトが書き込める場所（`~/.claude`、`~/.local/bin`、`~/.cache`、`/workspace` の中など）のスクリプトを、神託の `statusLine` から呼ぶ。ステータスラインは画面の更新のたびに実行されるので、書き換えられればそのコンテナでコードが動き続ける。全プロジェクト共通の設定から、プロジェクトごとに違うものが実行される。
- 神託の `statusLine` に `sigil-check statusline` とだけ書く（絶対パスにしない）。PATH の先頭の `~/.local/bin` に、プロジェクトのコードが同じ名前のものを置ける。

### sigil-check statusline

- `os.Args[1]` が `statusline` のときだけ、この動きにする。点検（11 章）は行わず、ファイル・ネットワーク・環境変数を見ない（画面の更新のたびに動くので、速く終わらせる）。
- 標準入力を 64 KiB まで読む。超えたら何も出さない。
- JSON は、使う項目だけを持つ構造体に読む。構文の誤りなどで読めなければ何も出さず、終了コード 0。
- 型の違う項目（`*json.UnmarshalTypeError`）があっても、その項目だけを飛ばし、読めた項目で表示する（Claude Code の版が上がって 1 つの項目の型が変わっても、行がまるごと消えないようにするため）。
- 項目名の大文字と小文字は区別しない（`encoding/json` の動き）。同じ名前が 2 つあれば後のものが勝つ。JSON を作るのは Claude Code で、プロジェクトのコードが入力を作る経路はないので、受け入れる。
- 文字列の値（プロジェクト名、モデル名、版）は、同じコンテナのプロジェクトのコードが影響しうる（フォルダ名など）ので、`clean` で制御文字と双方向の書式文字を取り除き、長さを切る（プロジェクト名 40・モデル名 15・版 20 文字）。長さは文字の数で数える。日本語などの全角の文字は画面で 2 文字分の幅になり、長いフォルダ名では行の後ろ（リミット）が見切れることがあるが、受け入れる（表示の幅を正しく数えるには幅の表が要り、標準ライブラリだけでは重くなる。40 文字の全角のフォルダ名はまれ）。
- プロジェクト名は `path.Base`。空・`/`・`.` なら出さない。現在のディレクトリ（`workspace.current_dir`、`cwd`）は使わない。
- `used_percentage` は `json.RawMessage` で受け、JSON の数値のときだけ `strconv.ParseFloat` で読む。0〜100 のときだけ、整数に**切り捨てて**出す（丸めると 99.5 が 100% になり、上限に達していないのに止められたように見えるため）。文字列・`null`・範囲外・float64 に収まらない数（`1e400`）・項目がないときは、その項目を出さない（`any` で受けると、`1e400` がエラーと一緒に 0 として入り、0% と出てしまうため）。
- 空の項目は飛ばし、残りを ` │ ` でつなぎ、先頭に目印を付ける。1 つもなければ（目印も）何も出さない。
- 想定外の panic では何も出さず、終了コード 1（値やスタックトレースを出さない）。
- 色とアイコンは sigil-check が出す固定の文字で、`clean` を通した値をその間に挟む。値に ESC は残らないので、値から色や端末の動きを変えることはできない。

### 利用者が書くもの（README）

```json
{
  "statusLine": { "type": "command", "command": "/usr/local/bin/sigil-check statusline" }
}
```

神託を書き換えたあとは、22 章と同じく `sigil stop` してから入り直す。

`statusLine` を書く前に、`sigil build` でイメージを新しくしてもらう（README で強く案内する）。古いイメージの sigil-check は引数を見ずに点検をまるごと実行するので、画面の更新のたびに点検が走る。`GH_TOKEN` を渡していれば api.github.com への問い合わせも毎回行い、版の問い合わせはそれぞれ最大 10 秒待つ。表示も複数行で崩れる。古いイメージの sigil-check は変えられないので、文書で防ぐ。

### セキュリティ

- ホストで新しく動くものはない（sigil 本体は変えない）。設計段階のセキュリティのエージェントのレビューは、ホストで新しく何かを動かす変更が対象なので行わない。
- 実行されるのはイメージの root 所有の `/usr/local/bin/sigil-check`（0755）で、プロジェクトのコードからは書き換えられない。神託は読み取り専用。
- 共有ボリュームには何も書かない（読むのは標準入力、書くのは標準出力だけ）。
- 出力は、そのコンテナの Claude Code の画面に出る。表示を偽られても、ほかのプロジェクトには広がらない。

### テスト（13 章に足す）

- すべての項目があるとき、`rate_limits` がないとき、片方だけのとき。
- `used_percentage` が範囲外・文字列・`null`・真偽値・オブジェクト・配列・`1e400` のときは、その項目だけ出さない。0 と 100 は出す。99.5 は 99%（切り捨て）。
- 型の違う項目があっても、読めたほかの項目は出す。
- 文字列の値の制御文字・双方向の書式文字が取り除かれ、長さが切られる。出力の ESC は、すべて sigil-check の固定の色の指定。
- 色の並び（DIM・項目ごとの色・区切り）がホストの設定と同じ。何かを出すときは、必ず先頭に目印（DIM の外）がある。ゲージの段の数としきい値（50%・80%）。
- `project_dir` が `/`・空・`.` のときは出さない。現在のディレクトリは出さない。
- 壊れた JSON・JSON でない入力・型の違う入力・上限を超える入力では何も出さず、終了コード 0。
- panic で何も出さず、終了コード 1。

### 実機での検証（14 章に足す）

1. `sigil -- sh -c '... | /usr/local/bin/sigil-check statusline'` に JSON を渡し、1 行が出る。壊れた JSON では何も出ない。`sigil-check`（引数なし）は今までどおり点検する。
2. 一時フォルダの神託に上の `managed-settings.json` を置き、コンテナで `claude` を起動すると、ステータスラインにプロジェクト名・モデル・版が出る（`/dev/tty` が要るので、利用者に cmux のペインで確かめてもらう）。
3. サブスクリプションでログインしたコンテナで 1 回応答をもらうと、リミットの使用量が出る。

## 決定事項

| 日付 | 決定 | 理由 |
|---|---|---|
| 2026-11-19 | Go 1.27.4 を使い、`.tool-versions` で固定する | 利用者の希望（最新版）。asdf で管理しているため |
| 2026-11-19 | シェル版のコンテナとの互換は持たない | 利用者は Go 版の導入後にコンテナを作り直す。layout ラベルによる検出だけ残す |
| 2026-11-19 | 仕様は superpowers の設計書（この文書）と実装計画で管理し、`docs/SPEC.md` は削除する | OpenSpec は npm パッケージで、ホストで npm のコードを動かさないというこのリポジトリの目的に反するため |
| 2026-11-19 | 承認記録は、前後の空白を無視して比べる（builder の判断） | シェル版の `$(cat …)` と同じ挙動にし、既存の承認を使えるようにするため |
| 2026-11-19 | `dev stop` で対象がなくても終了コード 0（builder の判断） | シェル版と同じ |
| 2026-11-19 | 設定エラーのファイル名はフルパスで出す（builder の判断） | プロジェクトと全体のどちらの設定か分かるようにするため |
| 2026-11-19 | 既存のコンテナに入るときは、設定・承認・op run を行わない（builder の判断） | シェル版と同じ。設定は作成時にだけ反映される（変更したら `dev stop`） |
| 2026-11-19 | ポート番号は 1〜65535 に限る（builder の判断） | 正規表現だけだと `0` や `70000` が通り、docker で分かりにくい失敗になるため |
| 2026-11-19 | イメージのツールは基本的にすべて最新版にする。ただし Node.js は最新の LTS | 利用者の方針。Node は npm パッケージとの互換性を優先 |
| 2026-11-19 | イメージのベースを Debian 13 (trixie) にし、最終ステージは公式 `php:cli-trixie`。拡張 zip / intl / bcmath は `docker-php-ext-install` で入れる | bookworm（glibc 2.36）では最新の tree-sitter CLI が動かない。apt の PHP は最新ではない（trixie は 8.4、公式イメージは 8.5） |
| 2026-11-19 | devbox-check の環境変数一覧から、公式 PHP イメージの ENV（`PHP_*` など）を名前を列挙して除外する | ホストから渡ったものだけを見せるため。パターン（`PHP_.*`）にすると、利用者が渡した `PHP_FOO` まで隠れてしまう |
| 2026-11-19 | `dev stop` の「ない」の判定は `docker rm -f` の終了コードではなく、inspect で行う（builder の判断） | `docker rm -f` は、版によっては存在しないコンテナでも成功するため |
| 2026-11-19 | `.env` に書けるのは、設定で列挙した名前で、かつ制御用ではない名前だけ。拒否する名前を `DOCKER_*` / `XDG_*` / `DEVBOX_*` / `GIT_*` / `OP_*` / `LD_*` / `DYLD_*` に広げる | 最終レビュー C1。`op run` が `.env` の行をすべて dev の環境にするので、`DOCKER_HOST` などで秘密を外部に送れた（シェル版にもあった穴） |
| 2026-11-19 | 大文字小文字やシンボリックリンクに左右されないよう、危険なパスはファイルの同一性で比べる | 最終レビュー I1。`cd /users/<name>` でホーム全体がマウントされた |
| 2026-11-19 | `~/.config` などの秘密情報を含む場所と、リポジトリを含む git ではないフォルダを拒否する | 最終レビュー I2。dotfiles の `~/.config` リポジトリで `~/.config/op` や全体設定がマウントされる。`~/src` で各リポジトリの `.git` が書き込める状態になる |
| 2026-11-19 | `.env` も承認の対象にし、確認の画面に 1Password の参照先を出す | 最終レビュー I3。無害に見える名前で、別の 1Password 項目の値を渡せた |
| 2026-11-19 | プロジェクトの `.devbox` / `.env` のシンボリックリンクと、特殊なファイル・大きなファイルを拒否する | 最終レビュー I4。リンク先の秘密がエラーに出る。`/dev/zero` で止まる |
| 2026-11-19 | コンテナの状態は `docker ps` で判定し、docker が使えないときはその旨を出す | 最終レビュー I5。Docker Desktop が止まっているときに、誤って「dev build を実行してください」「ありません」と出た |
| 2026-11-19 | inner でも承認記録を照合する | 最終レビュー M2。`DEVBOX_INNER` を外から設定されると、承認を回避できた |
| 2026-11-19 | コンテナの作成に失敗したら状態を見直し、別のペインが作っていればそれを使う | 最終レビュー M3。cmux でペインを同時に開くと、名前の衝突で片方が失敗した |
| 2026-11-19 | ホスト側のパスに `:` があればエラーにする | 最終レビュー M4。`-v` が `:` で区切るため、正しくマウントできない（macOS の Finder では `:` が `/` に見えるので、まれ） |
| 2026-11-19 | `.devbox` と `.env` の先頭の UTF-8 BOM を取り除く | 最終レビュー M6 |
| 2026-11-19 | プロジェクトの `.env` を op run にそのまま渡さず、確かめた「名前と参照の組」だけで作り直した一時ファイルを渡す。参照ではない行は扱わず、列挙されていない名前・拒否する名前の参照は注意を出して使わない。承認の対象も、生の `.env` ではなくこの組にする | コミット後のセキュリティレビュー（確認後の差し替え、dev と op run の解釈のずれ）。また、`.env` に列挙外の名前があると拒否する以前の方式は、Vite / Next.js などがアプリの設定を `.env` に置く普通の使い方で dev を起動できなくしていた（C1 の対処を置き換える） |
| 2026-11-19 | `.env` の参照に制御文字・引用符・バックスラッシュ・`$`・バッククォートがあれば拒否する | コミット後のセキュリティレビュー（端末の制御文字で確認の画面を偽装できた） |
| 2026-11-19 | 拒否する名前を、`DEVBOX_` で始まる名前すべてではなく、dev が読む名前（`DEVBOX`、`DEVBOX_INNER`、`DEVBOX_IMAGE`、`DEVBOX_CONTEXT`、`DEVBOX_PROJECT_DIR`、`DEVBOX_OP_TMP`）に絞る | 14 章の検証で使う `DEVBOX_TEST_VAR` まで拒否されていたため |
| 2026-11-21 | コマンド名を `dev` から `sigil` に改め、設定ファイル（`.devbox` → `.sigil`、`~/.config/devbox/devbox` → `~/.config/sigil/config`）、状態のフォルダ、コンテナ名・ラベル・ボリューム（`devbox-*` → `sigil-*`）、イメージ（`sigil:latest`）、環境変数（`DEVBOX_*` → `SIGIL_*`、イメージ内の目印 `SIGIL=1`）、点検のスクリプト（`sigil-check`）も、すべてそろえる。`dev` の互換は残さない | issue #4。`dev` は汎用的すぎて、役割が伝わらない。まだ使い始めたばかりで、守るべき既存の資源がほとんどないので、名前を全部そろえて分かりやすくする。全体設定のファイル名は、`~/.config/sigil/sigil` と同じ名前が続くのを避けて `config` にした |
| 2026-11-21 | `.sigil` がなく、改名前の `.devbox` だけがあるときは、名前を変えるよう知らせて止める | 黙って無視すると、渡すはずの環境変数やポートが渡らず、気づきにくいため |
| 2026-11-21 | 改名前の `.devbox` の検出は、通常のファイルのときだけにする | Jetify Devbox などは `.devbox/` というフォルダを作るため。名前だけで判定すると、そうしたプロジェクトで sigil が起動しなくなる |
| 2026-11-21 | `~/.config/sigil/` がなく、改名前の `~/.config/devbox/` があれば止めて知らせる。`DEVBOX_IMAGE` / `DEVBOX_CONTEXT` が設定されていて新しい名前がなければ注意を出す | 移し忘れると、全体設定の環境変数や指定したイメージが黙って使われなくなるため |
| 2026-11-21 | 承認のハッシュで、`.env` がないときの特別扱い（`.sigil` だけのハッシュ）をやめ、いつも同じ形式で計算する | 改名で承認記録の場所が変わり、シェル版の記録との互換を保つ意味がなくなったため |
| 2026-11-21 | `make install` は、`~/.local/bin/dev` が古い Go 版の dev だと確かめられたときだけ消す（実行はせず、埋め込まれた `devbox-check` の文字列で判定）。それ以外は消さずに知らせる | 別の `dev` というツールや、利用者のスクリプトへのリンクを消さないため |
| 2026-11-22 | 演出（16 章）を `internal/ui` に置き、標準エラーが端末のときだけ出す。`SIGIL_PLAIN` / `NO_COLOR` / `TERM=dumb` で抑える | issue #3。パイプやリダイレクト、色を嫌う環境で、今までどおりの出力を保つため |
| 2026-11-22 | `SIGIL_PLAIN` / `SIGIL_GLYPHS` は拒否する名前に入れるが、`NO_COLOR` と `TERM` は入れない | `NO_COLOR` と `TERM` は sigil 専用ではない一般的な名前で、コンテナに渡したい使い方がある（`sigil-check` も `NO_COLOR` を想定内として扱う）。`.env` から設定されても、色や演出が変わるだけで害がない |
| 2026-11-22 | 作成時の段階は実際の処理に合わせ、待ち時間を足さない。前半の段階は描き始めた時点で済んでいる | 演出のために起動を遅くしないため。見え方は実機で見てから見直す（利用者の判断） |
| 2026-11-22 | `sigil check` の整形は、ホストではなく `sigil-check` の側で行う | ホストで整形すると、信頼できないコンテナの出力をホストで解釈して描くことになるため |
| 2026-11-22 | エラーは 1 行目を世界観の言葉、2 行目を今までのメッセージ（普通の言葉での対処）にする。演出のモード（Plain など）にかかわらず同じ文言にする | issue #3。用語だけでは何をすればよいか分からないため、対処は必ず普通の言葉で残す。モードは見た目（色や動き）の切り替えで、文言は変えない |
| 2026-11-22 | `--help` の用語は〔〕で添えるだけにし、用語の対応表は載せない | 既存の説明に（）の補足があるので、用語と区別するため。エラー・注意・承認の画面で用語には必ず意味が添えてあり、対応表は冗長になるため（利用者の判断） |
| 2026-11-22 | 注意と案内では、用語に実際の意味を括弧で添えない。承認の画面だけは添える | 括弧で同じことを 2 回言うと冗長になるため（利用者の判断）。承認の画面はセキュリティ上の判断をしてもらう画面なので、読み違えがないよう意味を添え続ける |
| 2026-11-22 | 作成時の完了の明滅（3 回、約 0.5 秒）の分だけは、`docker run` のあとに待つ | コードレビューで「待ち時間を足さない」との食い違いを指摘された。明滅は issue で決めた演出なので、そのまま残す（利用者の判断） |
| 2026-11-22 | 描画中の端末の大きさの変更には追従しない | 描画中に端末を狭くすると、行が折り返して描き直しが崩れる。幅を変えなければ起きず、広げる分には崩れないので、今回は対応しない（利用者の判断） |
| 2026-11-22 | イメージに Python と uv / uvx を入れる。Python は apt ではなく uv で最新の安定版を入れ、apt の `python3-pip` は使わない | issue #10。Claude Code の MCP サーバー（多くは `uvx` で起動）が動かなかった。apt の Python（trixie は 3.13）は最新ではなく、「ツールは最新」の方針に合わない。システムの Python を root 所有の `/opt` に置き、パッケージは venv や `uvx` で入れる（利用者の判断で最新を選んだ）。`uvx` は wheel の有無では Python を選ばず、`requires-python` を満たす最初の Python（ふつうはイメージの最新版）を使う。出たばかりの版では、依存パッケージの wheel がまだなく、ソースからのビルドに失敗することがある。そのときは `uvx --python 3.14 <package>` のように版を指定する。版が上がると前の版で作った venv が動かなくなることも、最新を選ぶ代わりに受け入れる |
| 2026-11-22 | `wakatime-cli` をイメージの `/usr/local/bin` に入れる。`~/.wakatime/` はホストと共有せず、永続化もしない | issue #10。vim-wakatime は初回の起動で `wakatime-cli` を Python でダウンロードしようとして失敗した。PATH に `wakatime-cli` があれば自動更新をしないので、イメージに入れれば Neovim の設定を変えずに済む。`~/.wakatime/` を共有すると、コンテナから書き換えた実行ファイルがホストの WakaTime で動いてしまう（`.git` を読み取り専用にしているのと同じ理由）。オフラインのあいだの記録が `sigil stop` で失われることは、まれなので扱わない |
| 2026-11-22 | `~/.local` は永続化しない | `~/.local/bin` は PATH の先頭にある。全プロジェクト共通のボリュームにすると、あるプロジェクトのコードが置いたコマンドが、ほかのプロジェクトのコンテナで `git` などを乗っ取れる。また、Claude Code の公式インストーラーは本体を `~/.local/bin/claude` に置くので、永続化するとイメージを作り直しても古い Claude Code がボリューム側に残り続ける。`uvx` のキャッシュは `~/.cache` にあり永続化済みなので、MCP サーバーの起動には困らない（利用者の判断） |
| 2026-11-22 | Neovim の Python プロバイダ（pynvim）は入れない | 利用者のプラグインで Python を使うのは vim-wakatime だけで、それも `wakatime-cli` を入れれば不要になる。issue #10 の完了の条件のうち `:checkhealth provider` の項目は外す。必要になったら専用の venv に入れて `g:python3_host_prog` で指す |
| 2026-11-22 | LazyVim が使うツールのうち、lua5.1 / luarocks / libsqlite3-dev / bat / git-delta は apt で、lazygit は GitHub のリリースから入れる | issue #11。apt の lazygit（0.50.0）は古く、設定の書き方（`git.paging`）も今の版（`git.diffRenderers`）と違い、delta の明暗を端末に合わせる `--{{colorScheme}}` も使えない（利用者の判断で最新を選んだ）。delta はリリースがまれで、決めた時点では apt の版と最新が同じ（0.18.2）。luarocks を apt で root 所有の場所に入れるのは、lazy.nvim が hererocks で全プロジェクト共通のボリューム（`~/.local/share/nvim`）に Lua と luarocks をビルドしないようにするため。lazy.nvim の `rocks.hererocks` は既定の自動判定のままで、システムの luarocks が使われる。ただし、luarocks で入れたパッケージ（ネイティブの `.so` を含む）は今までどおり `~/.local/share/nvim/lazy-rocks` に置かれ、プラグイン本体と同じくプロジェクトをまたいで読み込まれる（issue #7 で扱う） |
| 2026-11-22 | delta と lazygit の設定は、`/etc/gitconfig` と `/etc/xdg/lazygit/config.yml`（root 所有）に置く | ホストの `~/.gitconfig` は渡さず、コンテナの `~/.config` は永続化しない。イメージに置けばビルドのたびに同じ内容になり、root 所有ならコンテナの中から書き換えられない。lazygit は XDG_CONFIG_DIRS（既定は `/etc/xdg`）も探すので、ENV を足さずに済む |
| 2026-11-22 | 画像の表示（snacks.image、`magick` / `chafa` / `ueberzugpp` など）、ゴミ箱、`xdg-open`、Ruby / Perl / Node のプロバイダは入れない | issue #11。コンテナの中の Neovim からは端末が kitty graphics protocol 対応だと分からず（`TERM` を固定し、端末を判定する環境変数も渡していない）、texlive や mmdc は重い。ゴミ箱は永続化せず、`trash-cli` はプロジェクトに `.Trash-<uid>` を作ることがある。ホストのブラウザは開けない。プロバイダは使うプラグインがほぼないので、設定で止める |
| 2026-11-23 | イメージに gh を入れ、GitHub のリリースから最新を取る。トークンはプロジェクトごとの fine-grained PAT を、そのプロジェクトの `.sigil` / `.env` で `GH_TOKEN` として渡す | issue #12。apt の版は古く、公式の apt リポジトリは鍵と取得先をイメージに足すことになる。lazygit と同じ取り方にそろえる。全体設定に書くと全プロジェクトに渡るので、プロジェクトの設定（承認の画面に出る）だけで渡す。GitHub MCP（リモート版）は、トークンを全プロジェクトで共有する `~/.claude`（`sigil-claude`）に書くことになるので勧めない |
| 2026-11-23 | `sigil-check` でトークンの種類（先頭の文字列）と期限（応答ヘッダー）を確かめ、権限そのものは確かめない。期限の問題は ✗ ではなく注意にする | issue #12。種類と期限は確実に分かる。権限は、fine-grained PAT ではトークンから読めず、書き込みの API を中身の誤りで呼んで 403 と 422 を見分ける方法は、GitHub が先に権限を調べる前提に頼り、崩れると本当に書き込む。点検の道具がすることとして危ないので、README の手順で一度、人の手で確かめる。期限が長いのは隔離が破れているわけではないので、失敗には数えない（利用者の判断） |
| 2026-11-23 | `~/.cache/gh` に、コンテナごとの tmpfs（`rw,noexec,nosuid,nodev`）を重ねる。`sigil.layout` の版は上げない | issue #12 のコードレビュー。gh は `gh run view --log` の Actions のログなどを `~/.cache/gh` に置き、そこは共有の `sigil-cache` の中なので、非公開のリポジトリのデータ（CI に出た秘密を含むことがある）がほかのプロジェクトのコードから読めた。issue #7 の「書き換えて、ほかで実行させる」とは逆の、「置かれたものを、ほかから読まれる」向きの問題で、#7 の方針（ふだんは共有のまま）では塞がらないので、gh を入れるこの変更で塞ぐ。gh の実行を包むスクリプトで `XDG_CACHE_HOME` を変える案より、docker の引数だけで済み、テストできる（利用者の判断）。gh が入っているのはこの変更より後に作ったイメージだけで、そのイメージで作るコンテナには必ず tmpfs が付くので、既存のコンテナを作り直させる必要はない |
| 2026-11-23 | `sigil-check` で、`~/.config/gh/hosts.yml` のトークン（コンテナの中での `gh auth login`）を ✗ にする。`gho_` / `ghu_` / `ghs_` には期限の案内を出さず、`GITHUB_TOKEN` が `GH_TOKEN` と同じ値なら数えない。期限の日付に UTC と添える | issue #12 のコードレビュー。ログインされると、すべてのリポジトリに届くトークンがあるのに「結界は完全です」になっていた。OAuth や GitHub App のトークンは期限のヘッダーがない・短いので、「期限を付けて作り直す」という案内は誤り。コンテナの時刻は UTC で、GitHub の画面と 1 日ずれて見えることがある |
| 2026-11-23 | `sigil commit` を足す。コンテナが書いた `.sigil-commit` を銘とし、ホストの git で確認のうえコミットし、push は別に確かめる | issue #13。`.git` を読み取り専用にしているので、コンテナの Claude Code はコミットできず、メッセージを手で写してコミットしていた。`.git` の一部を書けるようにする案は、サブモジュールや worktree の設定、git 自体の脆弱性などの穴が残るので採らない |
| 2026-11-23 | コミットするのは、既定で変更のあるものすべて。絞るときは、利用者がホストで `sigil commit -- <path>...` と打つ。コンテナが指定したファイルの一覧は使わない | `.github/workflows` などを紛れ込ませられないように。全部を見せて、利用者が判断する（利用者の判断） |
| 2026-11-23 | `git commit` ではなく、一時の index で tree を確定してから見せ、`commit-tree` と、元の値を条件にした `update-ref` でコミットする | 確認のあいだもコンテナは動いているので、確認のあとで `git add` すると、見せていない変更が紛れ込む。`commit-tree` はフックを実行せず、`commit.gpgSign` は見るので署名も効く（誤り。2026-12-08 の決定を参照）。本物の index は、コミットするまで変えない |
| 2026-11-23 | フックはホストで実行せず、コンテナで実行する（pre-commit、prepare-commit-msg、commit-msg、pre-push）。フックが失敗したらコミット（push）しない | `core.hooksPath` が作業ツリーの中を指すと、コンテナが仕込んだフックがホストで動く。`.git/hooks` のフックも、中から作業ツリーのコードを呼ぶ形が多い。フックは品質の関所として必ずどこかで実行したい（利用者の判断）。コンテナで実行すれば、結果を偽られてもセキュリティ上は失うものがない |
| 2026-11-23 | コンテナでフックを実行するとき、一時の index と object のフォルダを `GIT_INDEX_FILE` / `GIT_OBJECT_DIRECTORY` / `GIT_ALTERNATE_OBJECT_DIRECTORIES` で指す | コンテナの `.git` は読み取り専用で、フックの中の `git add` が index や object を書けないため。lint-staged などが `.git` の ref に書こうとして失敗しないかは、実機で確かめる |
| 2026-11-23 | 作業ツリーの中から読み込まれる git の設定、進行中のマージなど、gitlink の追加・変更、LFS、プロジェクトの外にあるフックがあれば、`sigil commit` は拒否する | 設定を書き換えられると、`-c` では打ち消しきれない方法（`core.sshCommand`、`gpg.program` など）でホストでコードを実行できる。入れ子のリポジトリは、ホストの git が中の設定を読むきっかけになる。LFS は pre-push のフックで実体を送るので、フックを止めると届かない。ホストで `git lfs push` を呼ぶと作業ツリーの `.lfsconfig` を読むので、必要になるまで対応しない（利用者の判断） |
| 2026-11-23 | 銘は、制御文字を取り除き、双方向の書式文字を拒否してから見せ、見せた内容をそのままコミットする（`#` の行も消さない） | 端末を操作されたり、見た目とコミットされる文字の並びを変えられたりしないように。読み直すと差し替えられるので、メモリから渡す |
| 2026-11-23 | 判断の画面（`.sigil` の承認、`sigil commit` の確認）に、色・枠・記号を付ける。動きは付けず、答えを受け取ったあとの処理にだけ付ける。意味を色だけで伝えない | 使っていてテンションが上がる見た目にしたい（利用者の判断）。それまでの「承認の画面は色や動きを付けない」を改める。入力を待つ行を描き直すと打った文字とぶつかり、画面を少しずつ出すと待ち時間が増えるので、動きは付けない |
| 2026-11-23 | コンテナが書いた内容（差分、ファイル名、銘、フックの出力）は、制御文字を見える形に置き換えてから sigil が色を付ける。`git --color` の出力は使わない | コンテナの ESC が混ざると、偽の表示を作れるため |
| 2026-11-23 | 刻印（`commit-tree` / `update-ref`）と push は、演出を描かずに行う。演出は、コンテナでフックを実行するあいだと、済んだあとの明滅・結果の枠にだけ付ける | 署名の pinentry や 1Password、SSH のパスフレーズの確認が端末に出ることがあり、描画とぶつかるため。待ち時間を足さない方針（16 章）にも合う |
| 2026-11-23 | 作業ツリーの中を指す `core.hooksPath` / `include.path` を、手で `git commit` するときのために `sigil` が知らせる機能は、別の issue にする | 今回の範囲を絞るため（利用者の判断） |
| 2026-11-23 | 最初のコミット（HEAD なし）では、本物の index を写さず、空の index から tree を作る | 利用者が add 済みの別のファイルが、pathspec の外なのに紛れ込むため |
| 2026-11-23 | HEAD にそろえるには `git reset -q HEAD -- :/` を使う（パスなしの `git reset -q` は使わない） | パスなしだと本物の `ORIG_HEAD` と HEAD の reflog に書いてしまうため |
| 2026-11-23 | LFS は、`.gitattributes` を読むのではなく、コミットに入るパスの `filter` 属性（`check-attr`）で調べる。`.lfsconfig` の有無は従来どおり | ファイルを自分で読むと、確かめてから読むまでにリンクへ差し替えられたり、`.gitignore` 済みの `.gitattributes`（git は使う）を取りこぼしたりするため。実際に適用される属性を git に聞くのが確実 |
| 2026-11-23 | `include.path` / `includeIf.*.path` は、値を解決し、作業ツリーの中を指せば（ファイルがなくても）拒否する | 読み込み元の一覧には、まだないファイルが出ないため。のちにコンテナが作ると読み込まれる |
| 2026-11-23 | `.git` が `<Root>/.git` の本物のフォルダでなければ拒否する（リンクされた worktree、`--separate-git-dir`、gitfile は対応しない） | gitfile が作業ツリーの中を指すと、「`.git` の中の設定は安全」という例外が、コンテナの書ける場所に効いてしまうため |
| 2026-11-23 | 設定の読み込み元は、見かけのパスとリンクを解いたパスのどちらかが作業ツリーの中なら拒否する | リンクを使った回避を防ぐため |
| 2026-11-23 | フックの場所は、設定ファイルの `core.hooksPath` から自分で求める（既定は `.git/hooks`、空は作業ツリーの最上位） | `rev-parse --git-path hooks` は、sigil が常に付ける `-c core.hooksPath=/dev/null` に上書きされるため |
| 2026-11-23 | 判断の画面（確認の画面、push 先、承認の画面）は、内容を `…` で切り詰めず、端末の幅で折り返す | 右端で切ると、銘の行末や、パスの `.env` のような末尾、改名の新しい側、リンク先、push 先のホスト、1Password の参照の項目名など、肝心な部分が見えなくなりうる。レビューで指摘された |
| 2026-11-23 | `sigil commit -- <path>` のパスは、今いるフォルダからのパスとして読み、プロジェクトの外を指せばエラーにする | git と同じ読み方でないと、サブフォルダで打ったパスが最上位から解釈され、意図しないファイルが対象になる（確認の画面には出るが、紛らわしい） |
| 2026-11-23 | `sigil commit -- <path>` で、`:` で始まる指定（pathspec の magic）を拒否する | `:(top)` や `:!` で、今いるフォルダからという決まりや、銘のファイルを外す指定をすり抜けられるため |
| 2026-11-23 | push の URL は、画面に出すときと pre-push のフックに渡すときに、URL の形なら userinfo を取り除く（scp の形の user は残す） | `remote get-url --push` は全体設定の `insteadOf` を反映するので、`https://user:TOKEN@host/...` のような認証情報が入りうる。そのままだとコンテナに渡り、docker exec の引数として `ps` にも見え、画面にも出る。セキュリティレビューで指摘された |
| 2026-11-23 | HEAD にサブモジュール（mode 160000）が 1 つでもあれば、変更がなくても `sigil commit` は拒否する（`add` より前に `ls-tree` で調べる）。「変更のない既存のサブモジュールはかまわない」を取り消す | `git add -A` はサブモジュールの中で `git status` を動かし、その子の git はコンテナが書ける入れ子の設定（`sub/.git/config`、差し替えた gitfile の先）と `.gitattributes` を読む。`filter.<x>.clean` がホストで実行されることを git 2.56.1 で再現した。キーの名前をコンテナが決められるので `-c` では防げない。最終レビューで Critical として指摘された |
| 2026-11-23 | push は `HEAD` ではなく刻印したコミットの id を送り（`<id>:<merge の ref>`）、件数と pre-push の入力もその id で求める。`--recurse-submodules=no` を付ける | 確認や pre-push のあいだに HEAD が動くと、利用者が見ていないコミットまで送ってしまうため。全体設定の `push.recurseSubmodules` で、サブモジュールの中の git を動かさないため |
| 2026-11-23 | `sigil commit -- <path>` のパスは `:(top,literal)<path>` として渡し、glob として読まない。既定は `:(top)` | `a[b].txt` が `ab.txt` まで拾うと、確認の画面の範囲と違うファイルが入る。`top` は、コンテナの pre-commit の cwd に左右されないため。`:(top).` は何にも一致しないので使わない |
| 2026-11-23 | LFS の `check-attr` は、確定した tree（`--source`）と作業ツリーの両方で調べ、どちらかが `lfs` なら拒否する | tree だけだと、`.gitignore` 済みで tree に入らないが `add` のときには効いていた `.gitattributes` を取りこぼす。作業ツリーだけだと、`add` のあとにコンテナが `.gitattributes` を書き換えると、コミットする tree と違う属性で判断してしまう |
| 2026-11-23 | 銘のファイルは `git add` の除く指定（`:(exclude,top).sigil-commit`）で外さず、`add -A -- <add の pathspec>` のあとで一時 index から戻す（HEAD があれば `reset -q HEAD -- ':(top,literal).sigil-commit'`、なければ `rm --cached -q --ignore-unmatch`）。ホストとコンテナの pre-commit で同じ手順にする。刻印後の本物の index の `reset` は除く指定を残す。`-- .sigil-commit` の指定はエラーにする | `.sigil-commit` を `.gitignore` に入れると（README の勧めどおり）、除く指定で名指ししただけで `git add` が「無視されたパス」として失敗する（git 2.47 / 2.54 / 2.56 で確認）。実機の確認で、コンテナの pre-commit がこれで止まった。テストは `.gitignore` に入れていなかったので見落とした。`reset` は `.gitignore` の影響を受けず、除く指定のままなら、利用者が add してあった銘のファイルの変更を消さずに済む |
| 2026-11-23 | 状態の印を ASCII の記号（`+` `~` `-` `→`）にする | 装飾記号（Dingbats）は端末やフォントで幅や大きさがそろわず、見栄えが悪かった（実機確認での利用者の判断） |
| 2026-11-23 | `sigil commit` の `d` は、ホストに delta があれば delta で差分を整形する。事前に制御文字を置き換え、`--no-gitconfig --paging=never --line-numbers` で呼び、なければ・失敗したら組み込みの表示に戻す。Plain / Mono では使わない | 読みやすさのための利用者の判断（issue #13）。差分はコンテナの内容なので、delta に生の制御文字を渡さず（出力は delta 自身の SGR と `ESC[K` だけになり `less -R` に渡せる）、`[delta]` の設定を読ませず、環境変数 `DELTA_FEATURES` は子プロセスにだけ空で渡して上書きする（`DELTA_FEATURES=hyperlinks` は `--no-gitconfig` でも OSC 8 を戻す。実機で確認）（hyperlinks で、コンテナが決めたファイル名が OSC 8 のクリックできるリンクになり、`.command` の実行につながるため）。受け入れる危険: 利用者が入れた delta（git や less と同じ立場）が信頼できない内容を解釈するので、delta 自身の不具合は残る。軽減は、事前の置き換え・`--no-gitconfig`・フォールバック |
| 2026-11-23 | CI を ci.yml（テスト・静的検査・ビルド・Codecov）と vulncheck.yml（govulncheck。定期実行も）に分ける | issue #5。定期実行は govulncheck だけでよく、ファイルを分ければ `if:` でほかのジョブを止める必要がない |
| 2026-11-23 | Actions は gh-actions-lock で固定する。拡張はホストに版を固定して入れ、ロックファイルは手元で作る。CI では拡張を入れず `--verify` も回さない。止めるのはランナー側の確認（ロックされたコミットで動くことと、ポリシー「Require lockfile」）に任せ、どちらも確かめられなければ YAML も SHA で固定する | issue #5。公式で、間接的に使う Actions も固定でき、ランナー側の確認と連動する（ほかの候補は pinact、unfunco/gh-pin、amenocal/gh-pin-actions）。拡張はほかのプロジェクトでも使うので、コンテナではなくホストに入れる（GitHub 公式で、gh 自体をすでにホストで信頼しているため。利用者の判断）。CI の `--verify` は、ロックファイルの誤りをランナーより先に知らせるだけの補助で、一人で開発するこのリポジトリでは、CI で拡張を入れて版を管理する手間に見合わない（利用者の判断） |
| 2026-11-23 | Dependabot に `cooldown`（7 日）を付ける | issue #5 のコードレビュー。新しい版が出た当日に PR が来ると、乗っ取られたリリースが、それが知られる前に取り込まれうる。Actions の更新は急がないので、7 日待っても困らない |
| 2026-11-24 | 1Password がない端末向けに、macOS のキーチェーンからも注入できるようにする。提供元は参照のスキーム（`op://` / `keychain://`）で分け、全体設定で提供元を切り替える仕組み（`secret://`）は作らない | issue #25（利用者の判断）。`.env` と `secrets.env` は端末ごとのファイルなので、スキームで分けるだけで端末ごとに使い分けられる。切り替えの仕組みは、1Password の参照とキーチェーンの項目名の対応づけが要り、大きくなる |
| 2026-11-24 | キーチェーンは、sigil が `/usr/bin/security find-generic-password` を実行して値を受け取る（「値を取りに行くのは op run で、sigil は受け取るだけ」の例外） | キーチェーンには `op run` に当たる仕組みがなく、cgo を使わないので Security.framework も呼べない。値がメモリに載るのは op run でも同じで、変わるのは sigil が外部コマンドを実行する点。絶対パスでの実行、service 名の文字の制限、出力の上限で守る |
| 2026-11-24 | 読むのは、全体設定の `keychain` で指定した専用のキーチェーンだけ。指定はプロジェクトの `.sigil` では書けない | 利用者は専用のキーチェーンを作って使っている。リポジトリが書ける `.env` で、ログインキーチェーンの項目（gh のトークンなど）を名指しされないように。今の 1Password（参照先はリポジトリが自由に書け、守るのは承認の画面だけ）より読める範囲が狭くなる |
| 2026-11-24 | 専用キーチェーンは、リンクを解いたパスが `~/Library/Keychains/` の直下にあり、`login.keychain(-db)` ではなく、本人が持ち主の通常のファイルであるときだけ使う。`security` にはリンクを解いたパスを渡す | 設計段階のセキュリティレビュー（H3・M3）。全体設定はリンクを許すので、ログインキーチェーンへのリンクでも通ってしまう。プロジェクトや dotfiles の下に置かれると、コンテナがファイルを持ち出して総当たりしたり、差し替えて解錠のパスワードを入力させたりできる。マウントされる場所だけを拒否する案より判定が単純で確実（利用者の判断） |
| 2026-11-24 | キーチェーンの参照は `keychain://<service>` だけにし、account では絞らない | 専用のキーチェーンなので service だけで項目が決まり、今ある項目をそのまま使える。同じ service の項目を複数作らないよう README で案内する（利用者の判断。レビュー L3 で `-a sigil` に固定する案も出た） |
| 2026-11-24 | キーチェーンから読むはずの名前は、読めなければ渡さない。ホストのシェルの同じ名前の値や、op run が設定した `keychain://...` の文字列には戻らない | 設計段階のセキュリティレビュー（H2）。キーチェーンに置いた権限の狭いトークンの代わりに、シェルの権限の広いトークンが渡りうるため |
| 2026-11-24 | 承認の対象があるかの判定にキーチェーンの組を含める。承認のハッシュは、優先順位を決める前のプロジェクトの組から作り、op run に渡す env ファイル（勝ったものだけ）とは分ける | 設計段階のセキュリティレビュー（H1・M4）。`.sigil` がなくキーチェーンの参照だけの `.env` で、承認を飛ばせた。勝ったものだけでハッシュを作ると、既存の承認が無効になり、全体の `secrets.env` の編集でプロジェクトの承認が変わる |
| 2026-11-24 | 全体の `secrets.env` の行は、`op://`・`keychain://`・生の値のどれでも、プロジェクトの `.env` の参照に勝つ | 7 章の op run の順序（全体が後で勝つ）と同じにし、プロジェクトで全体のシークレットを上書きされないため。生の値の扱いはレビュー（M6）で未定と指摘された |
| 2026-11-24 | `security` は最小の環境・作業フォルダ `/`・標準入力 `/dev/null`・制御端末なし（`Setsid`）・120 秒のタイムアウトで実行する | 設計段階のセキュリティレビュー（M1）。inner の環境には 1Password のシークレットが入っている。端末に直接パスワードを求められたり、ダイアログに誰も応えずに止まったままになったりしないように |
| 2026-11-24 | sigil は読み終えたあとにキーチェーンをロックし直さず、利用者が設定した自動ロックに任せる | 解錠中はホストのほかのプロセスも読めるが、コンテナからは届かず sigil の守る範囲の外。コンテナを作るたびにパスワードを聞かれるのを避ける（利用者の判断） |
| 2026-11-24 | 専用キーチェーンの項目は、承認さえ通ればどのプロジェクトからも読めることを受け入れる | 1Password の vault と同じ性質で、承認の画面に service 名を必ず出す。プロジェクトごとの許可の仕組みは、必要になったら別の issue にする（レビュー M5） |
| 2026-11-24 | 実機の検証で、テスト用のキーチェーンの作成・項目の追加・ロック・削除を Claude が `security` で行ってよい。テスト用のキーチェーンは `~/Library/Keychains/sigil-dev-test-*` に作り、終わったら消して検索リストが元に戻ったことを確かめる | 置き場所の制限があるので一時フォルダには作れない。利用者のキーチェーンは開かない（利用者の判断） |
| 2026-11-24 | `security` の子プロセスの環境は空にする。ロックされているときは macOS の解錠ダイアログに任せ、失敗したときの案内（`security unlock-keychain`）はエラーに添える | 実機（テスト用キーチェーン）で、空の環境でも読め、ロック時はダイアログが出て解錠後に値が返ることを確かめた。`-T ""` で作った項目は読むたびに確認が出た。表示できない文字を含む値は 16 進で出力された（README で、値は印字できる文字の 1 行にするよう案内する） |
| 2026-11-24 | 項目の足し方は、シェルではなく `security -i`（対話モード）の中で `-w <値>` を打つよう案内する | シェルで `-w 値` と打つと `ps` と履歴に残る。`-w` のあとにキーチェーンのパスを続けると、パスが値として読まれ、既定のキーチェーン（ログインキーチェーン）に入ってしまう |
| 2026-11-24 | ログインキーチェーンの拒否は、名前を小文字にして `login` で始まるもの（`login_renamed_*` を含む）と、`login.keychain(-db)` と同じファイル（`os.SameFile`）にする | タスクのレビューで、APFS は大文字小文字を区別しないので `Login.keychain-db` が判定をすり抜けると分かった（実機で再現）。パスワードを変えたあとに残る古いログインキーチェーンも拒否するため |
| 2026-11-24 | `security` の時間切れでは、プロセスグループごと止める（`Setsid` で作ったグループに `kill(-pid)`） | 子だけを止めると、孫がパイプを持ったままになり、待ちが長引いた（実装中に確かめた） |
| 2026-11-24 | プロジェクトの参照が全体の `secrets.env` の生の値・`op://` に負けた名前は、全体の値を読み込めたとき（op run から起動し直し、`secrets.env` を op run に渡したとき）だけ渡す。読み込めなければ注意を出して渡さず、`LookupEnv` には戻らない | ブランチ全体の最終レビュー（IMPORTANT 1）。全体の値が環境に入るのは op run 経由だけで、op run に `secrets.env` を渡すのは `op://` を含むときだけ。`op` のない Mac では、プロジェクトのキーチェーンの参照が捨てられ、ホストのシェルの同じ名前の値が代わりに渡っていた |
| 2026-11-24 | `security` に存在しないパスを渡したときに検索リストへ落ちるかは決着がつかなかったので、sigil は `security` を呼ぶ前にキーチェーンのファイルの存在を確かめる | 実機の検証（手順 5）で、存在しないパスも項目がないときと同じ終了コード 44 になり、見分けられなかった（ブランチ全体の最終レビュー） |
| 2026-11-24 | Bitwarden は今回の範囲に入れない | `bw` には `op run` に当たる仕組みがなく、セッショントークンの扱いが要る。`bws run` は別の製品（Secrets Manager）。必要になったら別の issue にする（利用者の判断） |
| 2026-11-24 | 読み取り専用のマウントの書式は `ro <パス>`。マウント先は `/workspace/<書かれたパスのフォルダ名>` に固定し、コンテナ内のパスは指定させない（issue #2） | 書き込めるマウントを将来足すなら `rw` を別の指定にすれば `ro` の意味が変わらない。`<host>:<container>` は `-v` の区切りと紛らわしく、フォルダ名で WakaTime や Claude Code が見分けられれば足りる（利用者の判断） |
| 2026-11-24 | `ro` はプロジェクトの `.sigil` でだけ書ける | 全体設定に書くと、すべてのプロジェクト（信頼できないものを含む）のコードからそのフォルダが読めるため。必要になってから足す（利用者の判断） |
| 2026-11-24 | マウントしたフォルダの中の `.env` などは隠さず、承認の画面と README で注意する | 空のファイルを重ねる方法は、`.env.local` やサブフォルダの `.env` などを覆いきれず、守れている気にさせるため（利用者の判断） |
| 2026-11-24 | `ro` の承認には、`.sigil` の文字列に加えて、解決したホスト側のパスとマウント先を含める。`ro` がなければハッシュは今までと同じ | 承認のあとにシンボリックリンクの向きを変えるだけで、別のフォルダがマウントされるのを防ぐため。既存の承認記録を使えるようにするため |
| 2026-11-24 | `ro` でマウントしてよい範囲を、全体設定の `ro_root` で決める（許可リスト）。`ro_root` がなければ `ro` はエラー | 設計段階のセキュリティレビュー（H1）。拒否リスト（`CheckSafe`）だけでは、`~/.kube`、`~/.claude`、`~/.local`（sigil 本体と承認記録）、別のプロジェクトの `.env` などを、信頼できない `.sigil` から読ませられた。範囲はホストの信頼できる側で決める（利用者の判断） |
| 2026-11-24 | `ro` は承認の前に加えて、`docker run` の直前にも解決し直し、承認したものと一致しなければ作らない。別の sigil のプロジェクトの中は拒否しない | 設計段階のセキュリティレビュー（H2）。承認から作成までに op run やキーチェーンのダイアログが入り、別のプロジェクトのコンテナにパスを差し替えられる窓が長くなる。別のプロジェクトを拒否すると、自分で開発しているライブラリを読むという主な用途ができなくなるので、残る短い窓は受け入れる（利用者の判断） |
| 2026-11-24 | `.sigil` に NUL があればエラーにする | 設計段階のセキュリティレビュー（M4）。承認のハッシュは NUL で区切るので、`.sigil` に NUL を入れて区切りをずらせないようにする |
| 2026-11-24 | マウント先の名前は、NFC / NFD の正規化をせずにバイト列で衝突を判定する | 設計段階のセキュリティレビュー（M1）への対応。コンテナ（Linux）ではバイト列が違えば別のフォルダになり、ほかのマウントを覆わない。標準ライブラリに正規化がない |
| 2026-11-24 | `ro` のマウント先には `safe.directory` を足さない | 実機の検証で、足さなくてもコンテナ内の `git log` / `git status` が動いた |
| 2026-11-24 | コミット後の自動のセキュリティレビューの指摘（`recheckMounts` のあと docker が元のパスを解決し直すまでの差し替え）には、追加の対応をしない | 20 章の「受け入れるリスク」と同じ窓で、利用者が判断済み。提案のうち、別のプロジェクトの中を拒否する案は主な用途を壊すので採らない（H2 と同じ）。作成後に `docker inspect` の `.Mounts[].Source` と比べる案は、Source が渡したパスそのもの（`/host_mnt/<パス>`）で、差し替えたシンボリックリンクの先は出ないので、検出にならない（実機の検証で Source の形を確かめた） |
| 2026-11-24 | `ro` のパスでは、全角空白（U+3000）や NBSP などの ASCII 以外の空白を拒否し、そのことをエラーで伝える | コードレビューの指摘。拒否はしていたが「表示されない文字」という分かりにくいメッセージだった。承認の画面で普通の空白と見分けられず、別のフォルダと見誤らせうるので、拒否は続ける |
| 2026-11-24 | `resolveMount` の中の `CheckSafe` は、`ro_root` の判定のあとの多重の守りとして残し、`ro_root` の判定を通さずに直接テストする | コードレビューの指摘。`ro_root` が `CheckSafe` を通っているので、`ResolveMounts` からは通常届かず、テストが別の理由で通っていた |
| 2026-11-25 | 承認した `ro` のマウントをラベル `sigil.ro` に残し、停止中のコンテナを `docker start` する前に、パスを解決し直して比べる。違えば起動せず、`sigil stop` を案内する | 2 回目の `/security-review` の指摘（確信度 6 で基準未満だが、利用者の判断で直す）。docker は起動のたびにマウント元を解決し直すのに、既存のコンテナの起動では設定も承認も通らないので、作成から次の起動まで（Mac の再起動をまたぐなど）差し替えの窓が開いていた。受け入れたのはミリ秒の窓だけである。`.sigil` を読み直して比べる案は、作成後に `.sigil` を変えただけで起動できなくなり、9 章（作成時のものを使う）と食い違うので採らない。ラベルなら作成時に承認したものそのものと比べられる。layout の版は上げない（ラベルのないコンテナには `ro` がない） |
| 2026-11-25 | ラベル `sigil.ro` のないコンテナは、`ro` がないものとして起動する。layout の版は上げず、`.HostConfig.Binds` との突き合わせもしない | コミット後の自動のセキュリティレビューの指摘（ラベルのない古いコンテナが確かめを素通りする）。ラベルなしで `ro` のマウントを持つコンテナを作れるのは、このブランチのラベルを足す前のコミット（未マージ・未リリース）でビルドした sigil だけで、利用者の `~/.local/bin/sigil` は置き換えておらず、検証で作ったコンテナは片付けた。版を上げると、`ro` を使っていないすべての利用者に作り直しを求めることになり、釣り合わない |
| 2026-11-25 | `ro` の確かめで出すエラーには、シンボリックリンクの先から作られたパスを生のまま載せない。ファイルシステムのエラーは理由だけを日本語にし（`fsReason`）、確かめ済みのパスを添える。差し替えた先は `%q` で出す | コードレビューの指摘（重要）。リンクの先は別のプロジェクトのコンテナなどが決められ、`EvalSymlinks` / `os.Stat` のエラーや「変わった先」の表示を通して、端末の制御文字（OSC 52 でクリップボードを書くなど）をホストの端末に送り込めた。承認の画面はエスケープしていたが、エラーの経路はしていなかった |
| 2026-11-25 | 写本があるときの確認の画面は「内容か、写本の場所が、新しいか前回の承認から変わっています」とし、inner での不一致は「承認されていないか、承認したあとで ro のフォルダの場所が変わりました」とする | コードレビューの指摘。ファイルが同じでも、シンボリックリンクの向きだけで聞き直す（止まる）ので、`.sigil` が変わったとだけ書くと、差し替えに気づけない。承認記録は 1 つのハッシュだけなので、どちらが変わったかは区別せず、両方の可能性を書く |
| 2026-11-25 | `project.Mount` に json のタグ（`host` / `container`）を付け、ラベル `sigil.ro` の形をテストで固定する | コードレビューの指摘。ラベルは既存のコンテナに残るので、Go の項目名を変えただけで読めなくならないようにする |
| 2026-11-25 | 停止中のコンテナを起動する前に、プロジェクト本体と Neovim の設定のマウント元は確かめない（issue #29 に分けた） | コードレビューの指摘。#2 より前からある問題で、`ro` の範囲の外のため |
| 2026-11-25 | `sigil.ro` ラベルは `ro` がなくても `[]` を付け、読んだ値は信頼できないものとして形と表示されない文字を確かめる | コードレビューの指摘。`.Config.Labels` にはイメージ（ベースの `FROM ${PHP_IMAGE}` や `SIGIL_IMAGE` で選んだもの）のラベルも入るので、イメージが `sigil.ro` を持つと、`ro` のないコンテナでもその値を読み、中のパスがエラーを通って端末の制御文字を送り込めた。マウントそのものは変わらない（docker は作成時の設定を使う）ので、素通りにはならない。layout の版は上げない（既存のコンテナは、表示されない文字の確かめで守られる） |
| 2026-11-25 | `CheckSafe` の「全体はマウントできません」から、プロジェクト向けの案内（「プロジェクトのフォルダで実行してください」）を外し、呼ぶ側で足す。`ro_root` では「ro_root には、他人のコードに見せてよいリポジトリの置き場（例: ~/src）を書いてください」と案内する | コードレビューの指摘。`ro_root ~` で、実行する場所を変えても直らない案内が出ていた。プロジェクトを決めるときの文面は今までと同じ |
| 2026-11-25 | `docker run` がコンテナを作ったあと起動に失敗すると、別のペインが作ったものと誤って扱い、壊れたコンテナが残る問題は、issue #30 に分ける | コードレビューの指摘。使用中のポートでも起きる、この変更より前からの問題。`ro` のパスが Docker Desktop のファイル共有の外にあると踏みやすくなる |
| 2026-11-25 | `CheckSafe` で、守る場所（`~/.config` などと、全体設定・状態のフォルダ）がシンボリックリンクなら、実体の場所も守る | コードレビューの指摘（重要）。守る場所を解決せずに比べていたので、`~/.config -> ~/src/dotfiles/config` のように dotfiles を `ro_root` の中に置いていると、`ro ~/src/dotfiles` で gh のトークンや `secrets.env` を読ませられた。`CheckSafe` はプロジェクト本体のマウントにも使うので、プロジェクト（書き込める）の同じ形の穴も塞がる。この置き方では `ro_root ~/src` そのものが拒否されるので、`ro_root` を狭くしてもらう。守る場所の**中**のリンク（`~/.config/gh -> ~/src/dotfiles/gh` など、守る場所の下の個々のリンク）まではたどらない（すべてを調べるのは重く、`ro_root` に秘密を置かないことは README で案内している） |
| 2026-11-25 | 存在しない `ro_root` は飛ばす。`ro` がどの `ro_root` にも入らないときは、飛ばした `ro_root` を添えてエラーにする。危険な `ro_root` は今までどおり止める | コードレビューの指摘。外付けのディスクの `ro_root` が外れているだけで、ほかの `ro_root` の中の `ro` まで使えなくなっていた。飛ばすと許す範囲が狭まるだけなので、安全側 |
| 2026-11-25 | `errTooBroad` の宣言を `CheckSafe` の説明の前に移す | コードレビューの指摘。説明のコメントが `errTooBroad` に付いていた |
| 2026-11-25 | `ro` は、ファイルシステムに触れる前に、文字列で `ro_root` の中かを確かめる | コードレビューの指摘。解決してから範囲を確かめていたので、信頼できない `.sigil` に `ro /net/<ホスト>/x` と書くだけで、承認より前に macOS の autofs が外部のホストへ接続した（IP の漏れ、止まったように待つ）。存在するかどうかで、ホストのパスも探れた。残るもの: `ro_root` の中のリポジトリに `/net/...` を指すシンボリックリンクを置かれると、解決のときに触れる。防ぐにはパスを 1 段ずつたどる仕組みが要るので、採らない（`ro_root` には信頼できるリポジトリの置き場だけを書く、と README で案内している） |
| 2026-11-25 | パスの空白に見える文字（U+115F、U+1160、U+2800、U+3164、U+FFA0）も拒否する | コードレビューの指摘。`unicode.IsPrint` が真で `unicode.IsSpace` が偽なので通っていたが、承認の画面で空白と見分けられない |
| 2026-11-25 | 止まっているコンテナを起動する前の確かめで、`CheckSafe` もかけ直す。`ro_root` は読み直さず、狭めたら `sigil stop` とする | コードレビューの指摘。作成のあとで守る場所が変わっても起動していた。`CheckSafe` はホームと守る場所だけで判定でき、設定を読まない。`ro_root` を読み直すと、既存のコンテナでは設定を読まない（9 章）ことと食い違う |
| 2026-11-25 | この変更より前に作った、止まっているコンテナが、イメージの壊れた `sigil.ro` ラベルで起動を拒否されうることは受け入れる | コードレビューの指摘。止まる側の失敗で、悪意のある（か壊れた）イメージを使ったときだけ起きる。`sigil stop` して作り直せば、`sigil.ro` を必ず付けるので起きなくなる |
| 2026-11-25 | `ro` がプロジェクトの中を指すときは、シンボリックリンクを解決する前に、文字列で拒否する。ほかのリポジトリの中のリンクは、パスを 1 段ずつたどる仕組みを入れず、受け入れたまま | コミット後の自動のセキュリティレビューの指摘。プロジェクト自身（信頼できないリポジトリ）が `ro_root` の中にあれば、自分の中に `/net/<ホスト>` へのリンクを入れて `ro` で指すだけで、承認より前に外部へ接続させられた。プロジェクトの中はもともと `ro` に書けないので、解決の前に拒否して塞ぐ。ほかのリポジトリの中にリンクを置くには、そのリポジトリにも書き込める必要があり、`ro_root` には信頼できる置き場だけを書く前提（README）なので、1 段ずつたどる仕組み（重く、誤りやすい）は入れない |
| 2026-11-25 | 解決する前のプロジェクトの判定では、書かれたパスの `ro_root` の部分を、解決済みの `ro_root` に置き換えてから比べる | コミット後の自動のセキュリティレビューの指摘。`ro_root` やホームがシンボリックリンク（`~/src -> /Volumes/Dev/src` など）だと、書かれた形と解決済みのプロジェクトのパスが一致せず、リポジトリの中のリンクを承認より前にたどっていた。置き換えは文字列だけで済み、ファイルシステムに触れない |
| 2026-11-25 | `ro` のパスは `EvalSymlinks` ではなく、解決済みの `ro_root` から 1 段ずつたどって解決する（`walkResolve`）。`ro_root` の外には触れず、プロジェクトの中のリンクはたどらない。これまでの「文字列での先の確かめ」（b708331、72bbdf7）と「1 段ずつたどる仕組みは入れない」の判断を置き換える | コードレビューの指摘（重要 2 件）。文字列での確かめは、NFD/NFC、ケルビン記号、別名のリンクなどの書き方の違いですり抜けられ、ほかのリポジトリ（別のプロジェクトのコンテナが書ける）に置かれた `/net/<ホスト>` へのリンクも、承認より前にたどっていた。書き方の違いを一つずつ塞ぐのをやめ、触れる場所そのものを `ro_root` の中に限る。プロジェクトの中かは、ファイルの同一性（`within`）で判定する。`ro_root` そのもの（信頼できる全体設定）の解決は、今までどおり `EvalSymlinks` |
| 2026-11-25 | 停止中のコンテナを起動する前の確かめでは、`EvalSymlinks` を使わず、記録したパスを 1 段ずつ `Lstat` し、シンボリックリンクがあればたどらずに止める | コードレビューの指摘（重要）。`walkResolve` で作成時は `ro_root` の外に触れなくしたが、起動前の確かめは `EvalSymlinks` のままで、作成のあとで差し替えられた `/net/<ホスト>` へのリンクを承認なしでたどっていた。記録したパスはシンボリックリンクを含まないので、リンクがあれば、それだけで「変わった」と言える。残るもの: ラベルのない古いコンテナがイメージから受け継いだ `sigil.ro` に `/net/...` のパスがあると、その途中を `Lstat` する（未リリースの版で作ったコンテナだけ。既存の判断と同じく受け入れる） |
| 2026-11-25 | `--version` / `-V` を足す。サブコマンドの `version` は用意しない（issue #6） | 利用者の判断。サブコマンドにすると、コンテナ内の `version` を `sigil -- version` で実行することになる。足すのはあとからでもできるが、取り消すのは難しい |
| 2026-11-25 | `--version` は、`sigil build` で作ったイメージの版を表示しない（issue #6） | 利用者の判断。表示には docker の呼び出し（`docker inspect`）が要り、docker がなくても版を確かめられることを優先する。イメージにラベルで版を残すのは、要るときに別の issue にする |
| 2026-11-25 | 版を埋め込む変数は、issue の案の `main.version` ではなく `sigil/internal/app.version` に置く | 表示を `internal/app` の `Run` で行うので、`main` から渡す引数を増やさずに済む。表示の組み立て（`versionString`）は、埋め込みの値とビルド情報を引数で受け取り、単体テストで両方の場合を確かめる |
| 2026-11-25 | `--version` は端末でもバナーを付けず、版の 1 行だけを出す | 利用者の判断。実機で、バナーのあとに版の行を出す形を試したが、知りたいのは最後の 1 行だけで、8 行のロゴの下から探すことになり見づらかった。`git --version` などと同じく 1 行にする。ロゴは `sigil help` とコンテナに入るときの演出で見られる |
| 2026-11-25 | Makefile の `git describe` の結果は、英数字と `._+-` だけでできていなければ埋め込まない | コードレビューの指摘。タグ名には `"` や `$` を使えるので、`-ldflags "..."` にそのまま入れると、細工したタグで `make build` のときにホストでシェルのコマンドが動く。タグを置けるならソースも変えられるので信頼の境界はまたがない（`/security-review` の判断）が、ホストで動く唯一の道具なので、数文字で塞げるものは塞ぐ |
| 2026-11-25 | `-dirty` は、`git describe --dirty` ではなく、コミットの側（`vcs.modified`）だけで示す。issue の案（両方に付ける）から変える | コードレビューの指摘。`git describe --dirty` は追跡していないファイルを数えず、Go の `vcs.modified` は数えるので、`v0.4.0 (commit 57a801c-dirty)` のように食い違うことがあった |
| 2026-11-25 | `--version` / `-V` の後ろの引数は、黙って捨てずにエラーにする | コードレビューの指摘。以前は `-V` がコンテナに渡っていたので、`sigil -V cmd` のつもりで打った人が、cmd が動かなかったことに気づけない |
| 2026-11-25 | `-X` の変数名が実在するかは、CI で確かめない。変数のコメントで、名前を変えたら Makefile も変えるよう書く | コードレビューの指摘（リンカーは存在しない名前の `-X` を黙って無視する）。CI の build ジョブは darwin 向けのクロスビルドで、Linux のランナーでは実行して確かめられない。Linux 向けのビルドを足すほどの重みはないと利用者が判断した |
| 2026-11-25 | `sigil build` は既定で `--pull` を付け、毎回違うビルド引数 `SIGIL_REFRESH` を渡す。Dockerfile では PHP 拡張・言語ランタイムのコピー・ユーザーの作成の後ろ、ツールを取ってくる手順の前で宣言する。`--no-cache` は既定にしない。速くビルドするための sigil 独自の指定は作らない | issue #16。`stable` / `latest` / `install.sh` は手順の文字列が変わらないので、docker のキャッシュで古い版が使い回され、「ツールは最新」の方針と README の説明（`sigil build` で更新）に合っていなかった。`--no-cache` を既定にすると、apt と PHP 拡張のコンパイルまで毎回やり直して遅くなる。apt の版は Debian の安定版で、変わるのはおもに修正版なので、土台のイメージが更新されたとき（`--pull` で検出される）に作り直されれば足りる。速くしたいときは、利用者の引数が後ろに来るので、`--pull=false --build-arg SIGIL_REFRESH=<固定の値>` で今までどおりキャッシュを使える。独自の指定を作ると「追加の引数は docker build へ」の決まりに例外ができるので作らない |
| 2026-11-26 | 言語ランタイムの `COPY --from` とユーザーの作成を `ARG SIGIL_REFRESH` より前に移す。古いイメージは sigil では消さず、README で `docker image prune` と `--pull=false` を案内する | コードレビューの指摘。ARG より後ろにあると、毎回 Go・Rust・Node の toolchain（数 GB）を書き直し、rustup の `chown -R` で複製のレイヤーも作っていた。どれも土台のイメージ（`--pull` で追う）と UID / GID だけで決まる。毎回 ID の違うイメージができるので、古いものが `<none>` として溜まるが、CLAUDE.md の「利用者の Docker 資源を消さない」に合わせ、消すのは利用者に任せる。Dockerfile の「ARG はイメージに残らない」というコメントは誤り（BuildKit は履歴に残す）なので直した |
| 2026-11-26 | モジュールのパスを `sigil` から `github.com/FrontWorksDev/sigil` に変える。`--version` は、`-X` の埋め込みがなければ `ReadBuildInfo()` の `Main.Version` を使う | 別の端末から `go install github.com/FrontWorksDev/sigil@<タグ>` で入れられるようにするため。`go install` はモジュールのパスと取得先の URL が一致しないと失敗する（`module declares its path as: sigil`）。`go install` では `-ldflags` が付かず、プロキシから取るので VCS の情報も入らないため、そのままでは `sigil dev (go1.27.4, ...)` となり、どの版か分からない。`Main.Version` には Go がタグ名を入れる。表示する値は `-X` と同じく英数字と `._+-` に限る。v0.5.0 までのタグはモジュールのパスが `sigil` のままで `go install` できないので、パスを変えたあとのコミットに新しいタグ（v0.6.0）を付けてリリースする |
| 2026-11-27 | `sigil-check` を bash から Go（`image/sigilcheck/`、標準ライブラリだけ）に書き直し、Dockerfile の多段ビルドでコンパイルする。点検の項目・表示・終了コードは変えない | issue #23。トークンの点検（#12）などで判定が増え、bash のままではテストできず、手で直すたびに壊れる恐れがあった。ホストの sigil はソースをビルドコンテキストに書き出すだけで、`sigil check` は `docker exec` の出力を流すままなので、ホストで新しく動くものは増えない |
| 2026-11-27 | コンパイルには既にある `go` ステージ（`golang:trixie`、毎回最新）を使い、パッチの版は `.tool-versions` とそろえない。`GOTOOLCHAIN=local` と `GOPROXY=off` を付ける | 別に版を固定したイメージを使うと、取ってくるイメージが増え、版を上げる手間も二重になる。go の行で下限はそろい、`GOTOOLCHAIN=local` なので土台が古ければビルドが失敗して気づける。ビルドの途中で外から toolchain やモジュールを取らせない |
| 2026-11-27 | `sigilcheck/go.mod` はリポジトリに置かず、`WriteContext` が書き出す | リポジトリに置くと入れ子のモジュールになり、ホストの `go test ./...`・`go vet`・`gofmt`・govulncheck と CI の対象から外れ、`//go:embed` でも埋め込めない |
| 2026-11-27 | 設計段階のセキュリティレビュー（issue #23）を受け、`sigil check` は `/usr/local/bin/sigil-check` を絶対パスで実行する。sigil-check の中でも、イメージの外の場所にあるコマンドは実行せず、実行するコマンドには秘密を渡さない。共有ボリュームの偽物を見つける点検の項目は、ここでは足さず #7 に残す | レビュー H1。共有ボリュームの `~/go/bin`・`~/.cargo/bin` が PATH の前にあり、別のプロジェクトが置いた偽の `sigil-check` や `gh` が、このプロジェクトのトークン付きで動いて偽の ✓ を出せた（bash 版からある穴）。ホストの変更は exec する名前の 1 行だけ。点検の項目を足すのは #7 の扱いと合わせて決める（利用者の判断） |
| 2026-11-27 | トークンの期限は `gh api` ではなく `net/http` で直接問い合わせる。URL 固定、リダイレクトしない、HTTP/1.1、ルート証明書はイメージのものを明示して読む | レビュー M1・M2。`gh` は PATH で差し替えられ、`GH_HOST`・`GH_DEBUG`・`SSL_CERT_FILE`・`HTTPS_PROXY` などプロジェクトが決められる環境変数で、偽の判定や値の表示につながる。標準ライブラリだけで済み、「gh が見つからない」の分岐もなくなる（利用者の判断） |
| 2026-11-27 | 判定は、分からないときは ✗ にする（fail-closed）。秘密情報は無いと分かったときだけ「見えない」、書き込みは読み取り専用のエラーのときだけ ✓、`CapEff` は 16 進数で 0 | レビュー H2・L4。bash 版の `-e` と `touch` は、リンク先のないシンボリックリンク、権限のエラー、同じ名前のファイルが先にある場合、`.git` がファイルの場合に、問題があっても ✓ を出しうる。bash 版より厳しくなる（利用者の判断） |
| 2026-11-27 | 書き込みの試しで ✓ にするのは `EROFS` のときだけにする（`EACCES` / `EPERM` は「確かめられない」の ✗） | 追加コミットの独立したセキュリティレビューと、security-guidance のフックの指摘（MEDIUM）。ホストに `.git` がなくマウントされていないとき、プロジェクトのコードが `.git` を作って `chmod 555` / `444` にすると、`EACCES` で偽の ✓ が出ていた（持ち主は書き換えられる）。sigil の実際のマウントは `:ro` で必ず `EROFS` になるので、ふつうの環境の表示は変わらない（利用者の判断） |
| 2026-11-27 | 環境変数の除外リストが Dockerfile の `ENV` の名前をすべて含むことを、テストで確かめる | CLAUDE.md の「`ENV` を足したら除外リストにも足す」は手で守る約束で、忘れるとイメージの変数がホストから渡されたように見える。テストにして、守らなければ止まるようにする |
| 2026-11-27 | `~/.cache`・`~/go`・`~/.cargo` を、全プロジェクト共有の `sigil-cache`・`sigil-go`・`sigil-cargo` から、プロジェクトごとのボリューム（`<コンテナ名>-cache` など）に変える。`sigil.layout` を 3 に上げる。issue #7 の「キャッシュは共有のまま」は取り消す | issue #7 フェーズ 1（#14・#15 を含む）。ハッシュの検証はダウンロードのときだけで、Go のビルドキャッシュ（サイズしか照合しない）、展開済みのソース、`uvx` / `npx` の環境、PATH の前にある `~/go/bin`・`~/.cargo/bin` を通じて、ほかのプロジェクトのコンテナでコードを実行できた。sigil の目的はサプライチェーン攻撃への対策なので、「信頼できないリポジトリだけ隔離する」のではなく、既定をプロジェクトごとにする（利用者の判断）。21 章 |
| 2026-11-27 | `sigil stop` はボリュームを消さず、ボリュームを消す `sigil purge` を足す。消すのは、ラベル `sigil.project` と名前の前方一致（`<コンテナ名>-`）の両方が合うものだけで、`/dev/tty` で確かめる（名前の条件は、下の設計段階のセキュリティレビューの行で完全一致に改めた） | 間違えて `sigil stop` しても、キャッシュやインストールしたものが消えないように（利用者の判断）。名前だけで見分けると、sigil が作っていない同じ名前のボリュームを消しうるので、ラベルも見る（利用者の判断） |
| 2026-11-27 | ボリュームのラベルは `docker volume create --label` で先に作って付け、`docker run --mount ...,volume-label=` は使わない。既にあるボリュームのラベルが違えば、コンテナを作らない | `--mount` の値は CSV として解釈され、パスのカンマからマウントの指定を差し込めるため。ラベルの違うボリュームを渡すと、sigil が作っていないものや別のプロジェクトのものを、このプロジェクトのコンテナで使ってしまうため |
| 2026-11-27 | 既存の共有ボリュームは消さず、中身も移さない。README で消し方を案内する | 利用者の Docker 資源を消さない方針（CLAUDE.md）。中身は信頼できないので、移すと汚染も移る |
| 2026-11-27 | #23 で回された「PATH 上の書き込める場所にある、イメージのコマンドと同じ名前のもの」を ✗ にする点検は、足さない | ボリュームがプロジェクトごとになり、置けるのは同じプロジェクトのコードだけになるため。そのコードはもともとコンテナの中で何でもできる |
| 2026-11-27 | 設計段階のセキュリティレビュー（21 章）を受け、ボリュームは名前の完全一致（3 つの名前）とラベルのバイトの完全一致（`{{json .Labels}}` を読む）で選び、あるかどうかは `volume ls` の完全一致で判定する。`sigil purge` はラベルの合うコンテナだけを消し、`docker volume rm` に `-f` を付けず、消す直前にラベルを確かめ直す。表示では書式の文字（Cf）も `ui.EscapeLine` で見える形にする | レビュー M3・M4・L1・L2・L3。前方一致は `foo` に対する `foo-1a2b3c4d-x` のような別のプロジェクトのボリュームにも合う。`--filter label=` と行単位の読み取りは値の余白を取り除くので、末尾が空白・改行のパスを別のパスと取り違えうる。`volume inspect` は、ないときも docker が使えないときも失敗する |
| 2026-11-27 | コンテナ同士のネットワーク（既定の bridge）と、共有のまま残る `sigil-claude`・`sigil-nvim-*` を通じたコードの実行は、21 章の「受け入れるリスク」に明記し、ネットワークは別の issue で扱う。#23 の点検を足さない理由も、共有の残る経路を踏まえて書き直す | レビュー M1・M2・L4。「ほかのプロジェクトに広がらない」と言い切るには、ボリューム以外の経路とフェーズ 2・3 までの経路を書いておく必要がある |
| 2026-11-27 | プロジェクトの特定（5 章）で、`git rev-parse --show-toplevel` の出力から取り除くのを、末尾の空白すべて（`TrimSpace`）から、git が付ける改行 1 つだけにする | 最後のコードレビュー（Important）。`foo ` の中で実行したのに隣の `foo` がプロジェクトになり、`sigil purge` で `foo` のコンテナとボリュームを、ラベルも一致したものとして消してしまう。ボリュームのラベルをバイトの完全一致で比べても、その手前でパスが丸められていては意味がない |
| 2026-11-27 | ボリュームの確認を `docker run` の直前（キーチェーンの読み取りのあと）に移す。`sigil purge` は、コンテナも消す直前にラベルを確かめ直し、動いているコンテナは確認の一覧で知らせる。`sigil stop` の案内は、purge で消せるボリュームがあるときだけ出す。`sigil commit` の最上位の確かめも、git の出力から改行だけを取り除く | `/code-review` の指摘。キーチェーンの解除ダイアログを待つあいだに別のペインの purge がボリュームを消すと、ラベルなしで作り直され、手で消すまでコンテナを作れなくなる。`docker rm -f` はほかのペインのセッションを終わらせるのに、README は「止まる」と書いていた。project.Resolve だけ末尾の空白を残すようにしたので、`sigil commit` が末尾が空白のフォルダで使えなくなっていた |
| 2026-11-27 | `~/.claude` をプロジェクトごとのボリューム `<コンテナ名>-claude` にし、全プロジェクトで共通にしたいもの（全体の `CLAUDE.md`、MCP、プラグイン、skills）は、ホストの `~/.config/sigil/claude/` を Claude Code の管理用ディレクトリ `/etc/claude-code` に読み取り専用でマウントして配る。ログインは全体設定から `CLAUDE_CODE_OAUTH_TOKEN` を渡す。`sigil.layout` を 4 に上げる | issue #7 フェーズ 2。共有の `~/.claude` では、hooks やプラグインでほかのプロジェクトのコンテナでコードを実行でき、会話の履歴も読めた。管理用ディレクトリなら 4 つすべてを置け、プラグインの本体は各プロジェクトがダウンロードするので広がらない（利用者の判断）。22 章 |
| 2026-11-27 | イメージの `/home/dev/.claude/.claude.json` に `{"hasCompletedOnboarding":true}` を置く | 実機で確かめたところ、空の `~/.claude` ではトークンを渡しても毎回テーマの初回画面が出た。このファイルがあれば出ない。空のボリュームは初回にイメージの中身を写すので、sigil のコードを変えずに済む |
| 2026-11-27 | 会話の履歴をまとめた集計と、claude.ai のコネクタは扱わない | 集計は、ラベルで `-claude` のボリュームを集めて使い捨てのコンテナで読めば、あとから足せる（利用者の判断）。コネクタは Claude Code ではほぼ使わない（利用者の判断） |
| 2026-11-27 | 設計段階のセキュリティレビュー（22 章）を受け、共通の設定のフォルダは、上の階層のリンクを解決したパスが守る場所でないこと・`g+w`/`o+w` でないこと・中にシンボリックリンクや書き込めるファイルがないことも確かめ、解決したパスを `-v` で渡してラベル `sigil.claude` に残し、停止中のコンテナを起動する前に確かめ直す。旧 `sigil-claude` のログイン情報は claude.ai 側で取り消すよう案内する | レビュー M1〜M3、L1〜L5、L8。docker は起動のたびにマウント元を解決し直すので、作成のあとにホストの `~/.claude` へのリンクに差し替えられると見えてしまう（20 章と同じ理由）。中のリンクは、コンテナの中では、プロジェクトが書き込める場所を指しうる。旧ボリュームのログイン情報は全プロジェクトのコードが読めたので、ボリュームを消しても無効にならない。`--mount` は CSV の差し込みがあるので使わない（21 章） |
| 2026-11-27 | `XDG_CONFIG_HOME` / `XDG_STATE_HOME` は絶対パスのときだけ使い、相対パスや空なら既定を使う | 22 章の設計段階のセキュリティレビュー（L6）。相対パスだとプロジェクトの中が基準になり、全体設定・承認記録・共通の設定を、コンテナが書き込める場所から読む。以前からの穴だが、22 章で共通の設定もそこから読むので、この変更に含める（利用者の判断） |
| 2026-11-27 | 神託のフォルダが `~/.config` の中にあるときは、sigil の設定フォルダ（`$XDG_CONFIG_HOME/sigil` を、最後の段を除いて解決したもの）の中だけを許す。sigil の設定フォルダそのものがリンクなら、その先は許さない | 実装中の判断。22 章の「`$XDG_CONFIG_HOME/sigil` そのものは除く」だけでは、sigil の設定フォルダを `~/.config/gh` などへのリンクにすると、gh のトークンなどを全コンテナに見せてしまう。dotfiles で `~/.config` 全体をリンクにする構成は通す |
| 2026-11-27 | 起動前の確かめ直しで神託が差し替えられていたときは、ro の `ErrMountChanged` とは別の `ErrClaudeSharedChanged` を使い、見出しを「神託が歪められました」にする | 実装中の判断。`ErrMountChanged` の文言は「ro のフォルダ」で、神託のときに読み違えるため |
| 2026-11-27 | Dockerfile では、Claude Code のインストーラーのあとに `~/.claude` の中を空にしてから `.claude.json` を置く | 実機の検証で、インストーラーが `~/.claude` に `.claude.json` のバックアップ（`firstStartTime` など）と空のフォルダを残していた。そのままだと全プロジェクトのボリュームに写る |
| 2026-11-27 | 神託のラベル `sigil.claude` は、コンテナの状態を読む `docker ps` で一緒に読む（`docker.Client.Info`） | 最後のコードレビュー（I1）。入るたびに `docker container inspect` を 1 回増やさないため。停止中のコンテナの確かめ直しも、このラベルを使う |
| 2026-11-28 | 共通の MCP サーバーは、プラグインに入れたものを神託の `enabledPlugins` で配る。`managedMcpServers` は、トークンの要らないリモートの（`https://` の）サーバーだけに使う。トークンの要る MCP（GitHub の MCP）は、使うプロジェクトの中で登録する | 実機の検証で、`managedMcpServers` に `command` で書いた MCP が出なかった。公式の資料では、`managedMcpServers` は `https://` の URL の http / sse のサーバーだけを受け付け、`command` や `${VAR}` は捨てる。`managed-mcp.json` なら `command` も書けるが、それ以外の MCP（プロジェクトの `.mcp.json` や画面の中での追加）を使えなくする。利用者の MCP はほぼプラグインから入れたもので、GitHub の MCP は 1 つのプロジェクトだけを触る前提（利用者の判断） |
| 2026-11-28 | `/code-review` を受け、`sigil commit` は古い layout のコンテナではフックを実行しない。神託の起動前の確かめ直しはフォルダの中も見て、`~/.config` の中の場所の判定は省く。作り直しの案内は、作成時の確かめが通るときだけ出す | 古いコンテナには共有の `sigil-claude` がマウントされたままで、`sigil` は拒否するのに commit のフックだけがそこで動いていた（layout を上げた 21 章からある抜け）。作ったあとで中にリンクを足すと、起動のたびに渡ってしまっていた。`XDG_CONFIG_HOME` を変えただけで起動できなくなっていた。不正な神託でも案内に従うと、コンテナを作れなくなっていた |
| 2026-11-29 | `~/.local/share/nvim`・`~/.local/state/nvim` を、全プロジェクト共有の `sigil-nvim-data`・`sigil-nvim-state` から、プロジェクトごとのボリューム（`<コンテナ名>-nvim-data`・`-nvim-state`）に変える。`sigil.layout` を 5 に上げる。プラグインを共有して `:ro` で重ねる案は採らない | issue #7 フェーズ 3。プラグイン・mason の実行ファイル・`.so` を書き換えて、ほかのプロジェクトの Neovim の中でコードを実行でき、shada・undo・swap も読めた。21 章の仕組みに足すだけで済む（利用者の判断）。実機では 1 回目の起動が約 30 秒・330MB で、許せる。`:ro` で重ねる案は、ヘッドレスでは起動したが、更新用のコンテナという新しい信頼の経路が要る。23 章 |
| 2026-11-29 | プラグインの版は、利用者の Neovim の設定（ロックファイルの場所）に任せ、sigil では固定しない | 実機の検証で、利用者の設定は `$SIGIL` があるときロックファイルを `stdpath("data")`（ボリューム）に置いていた。計画の「ホストの `lazy-lock.json` で版がそろう」は、この設定では成り立たない。sigil のコードで扱う問題ではないので、README で案内する |
| 2026-11-29 | `CheckSafe` で、ホームの下の守る場所の直下にあるシンボリックリンクの実体も守る。`~/.config/nvim` が dotfiles へのリンクなら、dotfiles とその親をプロジェクトや ro として開けなくする | 23 章のセキュリティレビュー M1（20 章より前からの問題）。dotfiles のリポジトリ（またはその親）をプロジェクトとして開くと、そのコードが `~/.config/nvim` の Lua を書き換え、全コンテナとホストの Neovim で実行させられた。共有のボリュームをなくしたあとに残る、プロジェクトをまたぐ経路なので、このフェーズで塞ぐ（利用者の判断）。マウントの元はリンクのままでよい（リンクはコンテナから書き換えられず、実体とその親は開けなくなる）。`~/.config/gh` などのリンクにも同じく効く |
| 2026-11-29 | `sigil purge` の一覧に `-nvim-state` があるとき、swap・undo（保存していない編集）も消えることを 1 行出す | セキュリティレビュー L4（利用者の判断） |
| 2026-11-29 | セキュリティレビューの残り（L3 同じパスの使い回し、L5 版のずれ、M2 移行の書き方）は、23 章と README に書く。古い layout のコンテナが残っていることを sigil から知らせる機能は足さない | 古いコンテナが残っていても、`sigil` は入らず（layout の判定）、`docker volume rm` はコンテナが使っているボリュームを消さないので、README の順に従えば気づける。同じパスの使い回しは 21・22 章のボリュームでも同じで、`sigil purge` で消せる |
| 2026-11-29 | 守る場所の直下のリンクで拒否したときは、エラーに原因のリンクのパスを添える。2026-11-25 の「守る場所の**中**のリンクまではたどらない」は、直下のリンクについて置き換える（深い階層のリンクは今までどおりたどらない）。`ro_root` が dotfiles を含むとエラーになることを README に書く | ブランチ全体のコードレビュー（重要 2 件）。`~/.config/x -> ~/src` のような広いリンクがあると、`~/src` の中のすべてのプロジェクトが拒否され、エラーに実体のパスしか出ないので、直す場所が分からなかった。`~/.config/nvim -> ~/src/dotfiles/nvim` では、`ro_root ~/src` も拒否される（安全側。`ro_root` には秘密を置かない方針どおり） |
| 2026-11-29 | `CheckSafe` のリンクの確かめを、`~/.config` は深さ 4 まで（見る項目は全体で 5000 まで）に広げ、数珠つなぎのリンクは途中のリンクの場所も守る。読みかけのフォルダは読めた分を確かめる。`ro_root` のエラーの例から `~/src` を外す | `/code-review` の指摘（重要 2 件と小さな指摘）。stow でファイルごとにリンクしていると、直下だけでは dotfiles を見落とした。途中のリンクが開けるフォルダにあると、張り替えて守る場所を差し替えられた。`~/src` は、dotfiles が `~/src` にあると拒否される値だった。利用者の環境で、深くたどって増えたリンクの先は dotfiles のほかは狭い場所だけで、ふだんのプロジェクトには効かないことを確かめた |
| 2026-11-29 | リンクを探すときの上限（5000）は 2 段目より深いところだけに数え、直下の項目は必ず見る。リンクの先はパスの要素ごとに解決し、途中で出会ったリンクの場所をすべて守る | コミット後の自動のセキュリティレビューと `/security-review`（どちらも MEDIUM）。上限を直下と共有していたので、`~/.config` の前のほうの大きなフォルダで使い切ると、後ろの `~/.config/nvim` のリンクを見落とし、b92d95f では拒否していた dotfiles が通った。リンクの先のパスの途中のフォルダがリンクだと、その場所を守らず、張り替えられた。利用者の環境で、`~/Documents/github.com` の中で拒否されるのは dotfiles だけであることを確かめた |
| 2026-11-29 | 深く探すときの上限は `~/.config` の直下のフォルダごとに数える。リンクの先がない・読めないときも、そこから先のパスを守る | コミット後の自動のセキュリティレビュー（MEDIUM 2 件）。上限をフォルダのあいだで共有すると、大きなフォルダで使い切り、ほかのフォルダの中のリンクを見落とした。先がまだないリンクでは何も守らず、dotfiles を開いたコードに先を作られた。守る場所が増えるだけなので安全側。1 つのフォルダの中で上限を超えた先は見ないことは受け入れる（利用者の環境では最大のフォルダでも上限に届かない） |
| 2026-11-29 | issue #7 フェーズ 4（信頼できないリポジトリのための隔離領域）は作らず、#7 を閉じる。21〜23 章の「やらないこと」にある隔離領域は、この行で取りやめとする | 隔離領域の目的だった「共有のボリュームから切り離す」は、フェーズ 1〜3 で全プロジェクトの既定になった。残る差は、全体設定の環境変数（`CLAUDE_CODE_OAUTH_TOKEN` などのトークン）を渡すかと、神託・`~/.config/nvim`（どちらも `:ro`）を見せるかだけ。知らないリポジトリは読むのが主で、ビルドや実行はほぼしない（利用者の判断）。読むだけならリポジトリのコードは動かないので、トークンが盗まれる経路は小さい。受け入れるリスク: 全体設定の環境変数は、信頼できないリポジトリのコンテナにも渡る。知らないリポジトリでビルド・実行（依存のインストールを含む）や、`.claude/settings.json` の hooks を信頼することは、そのコンテナに渡したトークンを渡すのと同じなので、利用者がそのつど判断する |
| 2026-11-29 | pnpm / yarn は、corepack ではなく `npm install -g pnpm yarn` で入れ、`\|\| true` を外す。npm の corepack パッケージは使わない | issue #38。Node 26（`node:lts-trixie-slim`）から corepack が同梱されず、`corepack enable \|\| true` が黙って飛ばされていた。corepack は npm に単体のパッケージとして残っていて、それなら `packageManager: yarn@4` のプロジェクトも動くが、使っているプロジェクトがなく、yarn は 1 系があればよい（利用者の判断）。実機で確かめたところ、pnpm 12 は `packageManager` の版を `~/.local/share/pnpm`（コンテナごと）にダウンロードして切り替え、キャッシュ（`~/.cache/pnpm`・`~/.cache/yarn`）はプロジェクトごとのボリューム（21 章）に入るので、ほかのプロジェクトには広がらない |
| 2026-11-29 | Bun は公式イメージ `oven/bun:debian` から `/usr/local/bin/bun` をコピーし、`bunx` はリンクにする。`ARG SIGIL_REFRESH` の後ろ（uv と同じ）に置き、`ENV` は足さない | issue #47。root 所有の場所に置けば `bun upgrade` などで書き換えられない。`install.sh` は書き込める `~/.bun` に入れるので採らない。`latest` と同じイメージだが、glibc の版であることを名前で示すため `debian` のタグにする。実機で確かめたところ、キャッシュ・`bun add -g`・`bunx` の取ってきたものはすべて `~/.bun`（コンテナごと）に置かれる |
| 2026-11-29 | pnpm のストアを `ENV pnpm_config_store_dir=/home/dev/.cache/pnpm/store`（プロジェクトごとのボリューム）にする | 実機の検証で、pnpm はハードリンクを張るためにストアをプロジェクトと同じファイルシステムに置こうとし、バインドマウントのプロジェクトの直下に `.pnpm-store/` を作った（ホストの作業ツリーに残り、`git status` に出る）。別のファイルシステムなので node_modules へはコピーになり少し遅いが、作業ツリーを汚さず、コンテナを作り直しても残る（利用者の判断）。`pnpm_config_*` は確かめた名前（`npm_config_store_dir` と `PNPM_STORE_DIR` は効かなかった） |
| 2026-11-29 | pnpm のストアの場所を、イメージの `~/.config/pnpm/rc`（`store-dir=`）にも書く。`npm_config_store_dir` は使わない | `/code-review` の指摘（重要）を実機で確かめた。`packageManager` で pnpm 9・10 に切り替わると、その版は `pnpm_config_store_dir` を読まず、プロジェクトの側に `.pnpm-store/` を作った。9・10 は rc と `npm_config_store_dir` を読み、12 はどちらも読まない。`npm_config_store_dir` は npm がコマンドのたびに警告を出すので、rc にする |
| 2026-11-29 | sigil-check が `yarn`・`pnpm` の版を問い合わせるときは、`HOME=/nonexistent` を渡す | `/code-review` と `/security-review` の注意（どちらも報告の基準より下）。yarn 1 は `~/.yarnrc` の `yarn-path` に書かれた JS を実行するので、同じプロジェクトのコードが点検の結果（版の行）を偽れた（実機で再現した）。HOME はコンテナごとでプロジェクトをまたがないが、作業フォルダを `/` にしてプロジェクトの設定を読ませない方針と同じく、書き込める場所の設定を読ませない。ほかのツールは、HOME を外したときの動きを確かめていないので、今までどおり渡す |
| 2026-11-29 | 上の行を改め、sigil-check はすべてのツールに、本物の HOME ではなく `HOME=/nonexistent` を渡す。wakatime-cli だけは、呼び出しのたびに作る空の一時フォルダを渡し、終わったら消す | コミット後の自動のセキュリティレビュー（MEDIUM）。yarn・pnpm だけ外すのは拒否の一覧で、composer（グローバルのプラグイン）、luarocks（`~/.luarocks` の Lua の設定）など、ほかにも HOME の下の設定からコードを実行しうるものが残った。既定で外す形にする。実機で、全ツールが `HOME=/nonexistent` で版を出すことを確かめたが、wakatime-cli だけは HOME にログのフォルダを作れないと版を出さないので、空のフォルダにする。全ツールに空のフォルダを渡す形も試したが、go が版を出したあと裏でテレメトリーを `~/.config/go` に書き、消したあとにフォルダが残った（`GOTELEMETRY` の環境変数では止まらない）。XDG_* や COMPOSER_HOME は渡さないので、既定の HOME の下になる |
| 2026-11-29 | Playwright（Chromium）の依存関係を、パッケージ名を明示して apt で入れる（共有ライブラリ 20 個とフォント 3 個）。ブラウザの本体と Firefox / WebKit の依存関係、X サーバー（xvfb）は入れない | issue #50。コンテナの中は root になれず、`npx playwright install-deps` が使えない。ビルドのときに root で実行すると npm のコードを root で動かすので採らない。Playwright のエラーが示した 16 個は既定の headless shell の分だけで、実機で `channel: 'chromium'` が `libatk-bridge-2.0.so.0` の不足で起動しなかったので、ブラウザと同梱の `.so` を `ldd` で調べて 4 個を足した。フォントがないと日本語が豆腐になるので、Playwright の install-deps が入れるものから欧文・日本語・絵文字を選んだ。ブラウザの版は Playwright の版ごとに違うので各プロジェクトで入れ、置き場所はプロジェクトごとのボリューム（21 章）なのでほかのプロジェクトでは実行されない。apt のライブラリは root 所有の場所に入るだけで、共有のボリュームには何も置かない。層の大きさは arm64 で約 250MB。`headless: false` は画面がないので動かないが、要るようになったら別に考える |
| 2026-11-29 | Playwright の依存関係の apt も、ほかの apt と同じく `ARG SIGIL_REFRESH` より前に置き、`sigil build` では作り直さない。Debian のセキュリティ更新は、土台の `php:cli-trixie` が作り直されて `--pull` で取り直したとき（または `sigil build --no-cache`）に入る | `/code-review` の指摘（nit）。libnss3 などは、Chromium がプロジェクトの開かせる信頼できないページを描画するときに使うので、更新の遅れの影響はほかの apt より大きい。ただ、遅れるのは既存の apt も同じで、毎回 `apt-get upgrade` する形はビルドが遅くなり、全部の apt に関わるので、この issue では変えず、issue #51 で考える（利用者の判断） |
| 2026-11-30 | 外部コマンドの実行を `internal/runner`（`Runner` / `Opts` / `Exec`）1 つにまとめ、`docker.Runner`・`docker.EnvRunner`・`gitcommit.Runner` と `app.Deps.Cmd` をなくす。標準入力は、要る呼び出しが明示したときだけ渡し、渡すのは `docker build` だけにする | issue #24。`docker.ExecRunner` がいつも `os.Stdin` をつないでいて、信頼できないリポジトリの中で動く git にも端末の入力が渡っていた。`docker build` は、利用者が付けた `-f -` で Dockerfile を標準入力から読むことがあるので渡す（利用者の判断）。`Deps.Security`（時間切れ・`Setsid`・空の環境という専用の隔離が要る）、`Deps.Pager`、`syscall.Exec` の経路は、形が合わないので別にしておく。24 章 |
| 2026-11-30 | `project.Resolve` は `git rev-parse --show-toplevel` を使わず、カレントディレクトリから上へ `.git` を探して最上位を決める | 24 章の設計段階のセキュリティレビュー（HIGH）。git の答えは `core.worktree` や `gitdir:` で変えられ、git リポジトリではないプロジェクトや、サブフォルダの `.git` で、ほかのプロジェクトを含むフォルダを書き込み可能でマウントさせられた（以前からの穴。一時フォルダで再現した）。git の答えを確かめる案より仕組みが小さく、信頼できないリポジトリで外部コマンドを動かさずに済み、git にシークレットを含む環境を渡すこと（レビュー e）もなくなる（利用者の判断）。同じ呼び出しを変える PR 1 に、別のコミットで入れる（利用者の判断）。`core.worktree` を使った正当な構成では `.git` のある場所がプロジェクトになるが、受け入れる |
| 2026-11-30 | `ui.Sanitize` は、`ui.Escape` が見える形に直す文字を、改行・タブも含めてすべて取り除く。判定は `unsafeRune` 1 か所で共有する | issue #24。`Sanitize` は C0 / DEL / C1 しか取り除かず、U+202E や U+200B でフォルダ名・コンテナ名の見た目を偽れた。レビューの (d) で、異体字セレクタ・結合文字（Mn）や、見えないハングルの埋め字（U+3164 など）は `unicode.IsPrint` が印字できるとするので、`Escape` でも直らないことが分かった。基準を広げると `Escape` の表示（git の出力など）にも効くので、この PR では基準を共有するところまでにし、別の issue（#53）で扱う |
| 2026-11-30 | 24 章の設計段階のセキュリティレビューのほかの指摘: `docker build` の標準入力（T3）は受け入れる。`.sigil` / `.env` から `docker build` の引数を足す経路はない。標準入力を外したほかの docker の呼び出し（T5）は、入力を読まず、資格情報のヘルパーも端末を使わないので、問題ない。`runner.Exec` のエラーに `Env` の値が出ないことをテストする（T4）。`rev-parse` に `SafeConfig` や最小の環境を付ける案（T2、e）は、git を呼ばなくなったので要らない | 指摘ごとに、対応したか、当てはまらない理由を残す（CLAUDE.md） |
| 2026-11-30 | `findRepoTop` は `.git` をリンクをたどって確かめ（`os.Stat`）、最初に見つけた `.git` の持ち主が、リンクそのものとリンク先のどちらかでも自分でなければ cwd をプロジェクトにする。テストは、一時フォルダの上に `.git` があるときは理由を出して飛ばす。空の `.git` で入れ子のリポジトリの拒否（`checkNoNestedRepos`）が飛ぶ指摘は、この PR では直さない | `/code-review` の指摘。git を呼ばなくしたことで、git の持ち主の確かめ（`safe.directory`）がなくなり、ほかのユーザーが `/Users/Shared/.git` などを置くと、その下で実行したときにフォルダ全体がマウントされた（この PR で入った後退）。`Lstat` では、先のないリンクを `.git` と数えるのに読み取り専用マウントは付かず、コンテナに消されるとプロジェクトが上に広がった。リンクそのものの持ち主も見るのは、コミット前の自動のセキュリティレビューの指摘（MEDIUM。リンク先だけを見ると、ほかのユーザーが自分のリポジトリの `.git` へのリンクを置けば通った）。空の `.git` の件は以前からある（コンテナで `git init` すれば同じ状態を作れた）うえ、既存のコンテナはプロジェクト全体を書き込み可能でマウントしているので、あとから clone した入れ子の `.git` はこの確かめと関係なく見える |
| 2026-11-30 | `.git` を置いたフォルダが自分のものでないとき、ハードリンクが複数ある `.git` ファイルのときは、`.git` を使わず cwd をプロジェクトにする | 持ち主の確かめを足したコミットへの、独立したセキュリティレビューの指摘（High）。macOS にはハードリンクの制限（Linux の `protected_hardlinks`）がないので、ほかのユーザーが `/Users/Shared/.git` として利用者のファイルへのハードリンクを置くと、`.git` の持ち主は利用者になり、`/Users/Shared` 全体を書き込み可能でマウントさせられた（入れ子のリポジトリの拒否も飛ぶので、ほかのリポジトリの `.git/hooks` を書き換えられる）。フォルダはハードリンクできず、ほかのユーザーが利用者の持ち物のフォルダを作ることもできないので、最上位のフォルダの持ち主で防ぐ。`CheckSafe` で `/Users/Shared` や `/private/tmp` を拒否する案は、以前からの穴の守りを足すもので、この PR の範囲を超えるため別に扱う |
| 2026-12-01 | `app.go` を役割ごとのファイル（`settings.go`・`container.go`・`build.go`・`ls.go`・`stop.go`）に分け、テストのファイルも対応させる。`commit.go` の差分の表示は `commit_diff.go` に移し、`commit_test.go` も `commit_diff_test.go`・`commit_hooks_test.go`・`commit_fake_test.go`（偽物と環境）に分ける。`run` は「何も見ずに答えるもの → 下準備と docker の確認 → プロジェクトを特定しないもの → プロジェクトを特定してから動くもの」の順に並べ、プロジェクトの特定（`resolveWorkspace`）とコンテナに入る部分（`enter`）を関数に分ける。リンクを解いた cwd は 1 か所で求める。動きは変えない | issue #24 の PR 2。`app.go` が 900 行を超え、`run` で `switch first(args)` が 4 回、`filepath.EvalSymlinks(cwd)` が 2 回出てきて、サブコマンドごとに何を用意してから動くのかが読み取りにくかった。パッケージは分けない（Go の流儀で、テストもパッケージの中から偽物を使っているため）。順序のうち、テストで守られていなかったもの（build / ls はプロジェクトを特定しない、help / --version は op の一時フォルダに触れない、起動し直された側では改名前の環境変数の注意を出さない）には、テストを足した |
| 2026-12-01 | シンボリックリンクの `.git` は、プロジェクトの特定に使わず、読み取り専用でもマウントしない（`checkGit` は `os.Lstat` だけで判定し、`HasGit` は `project.PlainGit`）。最初に見つけた `.git` を使わなかったときは、場所と理由を注意として出す | PR 2 への `/code-review` の指摘（important）。docker は `-v` のホスト側のリンクをたどるので、コンテナのコードがサブフォルダに `.git -> ~/.ssh` を作り、利用者がそこで `sigil` を実行すると、新しいコンテナに `~/.ssh` が読み取り専用でマウントされた（PR 1 で `.git` を探してプロジェクトを決めるようにしたことで、サブフォルダでも効くようになった。`.git -> /` ならホスト全体。git リポジトリではないプロジェクトの最上位のリンクは以前から）。実機で、リンク先の一時フォルダがマウントされることと、直したあとはマウントされないことを確かめた。リンク先を `CheckSafe` で確かめる案より単純で確実なので、リンクはすべて使わない（利用者の判断）。先のないリンクは以前は数えずに上へ探したが、使わないものとしてカレントディレクトリにとどまる（狭くなる側）。動きを変えない PR 2 に入れるのは、利用者の判断（別コミット） |
| 2026-12-02 | 手動の git 操作の危険（作業ツリーの中を指す `core.hooksPath`・include、`.git/hooks` の実行できるフック、サブモジュール、作業ツリーの中の git のフォルダ）を、`sigil` でコンテナに入るときに知らせる。git は呼ばず、sigil が設定と index を自分で読む | issue #20。`sigil commit` は守られるが、手動の `git commit` などでは、コンテナが書き換えたものがホストで動く。git を呼ぶ案は、24 章の決定（信頼できないリポジトリの中でホストの git を動かさない）に逆戻りするうえ、sigil が付ける `-c core.hooksPath=/dev/null` で答えが変わるため採らない。読む対象は、コンテナから読み取り専用の `.git` と、作業ツリーの外の利用者の設定なので信頼できる（利用者の判断） |
| 2026-12-02 | 注意は、コンテナを作るときと、見つけたものが前回と変わったときだけ出す（記録は `$XDG_STATE_HOME/sigil/gitwarn/<Key>`）。`.git/hooks` の実行できるフックも知らせる | 毎回出すと `sigil nvim` などのたびに煩わしい。作成時だけだと、あとから husky を入れたときに気づけない。pre-commit（Python の道具）が入れるフックは、作業ツリーの設定に書かれたコマンドを実行するので危険（どれも利用者の判断） |
| 2026-12-02 | 25 章の設計段階のセキュリティレビューの指摘のうち、次を採る: `.git` なしで作ったコンテナであとからできた `.git` を知らせる（ラベル `sigil.git`、毎回出す）。ファイルは `Lstat`・`O_NONBLOCK` と `O_NOFOLLOW`・`Fstat` で開く。index は順に読み、エントリーの数を偽ってもファイルの終わりで止め、mode は種別で比べる。注意の文は 1 つの関数で組み立て、200 文字で切る。`$XDG_CONFIG_HOME` が空なら `~/.config`。`gitdir:` は最初の行だけ。本物の git との比較をテストに足す | コンテナが作った（または作成後にホストで `git init` した）`.git` は読み取り専用でマウントされておらず、`core.fsmonitor` を書けば `git status` だけでホストでコードが動くのに、ほかの判定では見つからない（High）。ほかは、ホストで開くファイルで止まらないため、コンテナが決める文で画面を偽らせないため、git の解釈とのずれを減らすため |
| 2026-12-02 | 25 章の設計段階のセキュリティレビューの指摘のうち、次は採らない: コマンドを実行する設定キー（`filter.*`、`core.fsmonitor`、`core.sshCommand` など）や `core.worktree` の検出、linked worktree の注意、危険が続くあいだ毎回（または 24 時間ごとに）出すこと、index の結果のキャッシュ | 設定キーと `core.worktree` は、コンテナから書けない `.git` か利用者の全体の設定にあり、動くのは利用者が入れたコマンドだけ（17 章で filter を許したのと同じ考え）。コンテナが書ける `.git` は別の注意で知らせる。linked worktree の共通のフォルダは本体の `.git` の中で、本体も読み取り専用でマウントされる。出す頻度は利用者が決めた。キャッシュは、実機で時間を測ってから考える（25 章「読むもの」） |
| 2026-12-02 | `/code-review` の指摘を直す: `.git/hooks` そのものが作業ツリーへのリンクなら、フックがなくても知らせる。コンテナが書ける `.git` では `.git` の中身を読まず、その注意だけを出す。include で一度読んだファイルも、連なりの外ならもう一度読む（git と同じく後の値が勝つ）。「確かめられませんでした」では `sigil commit` の案内を変えない。CRLF のファイルの `\r\n` を `\n` として読む。`sigil commit` も、コンテナが書ける `.git` なら、ホストの git を呼ぶ前に拒否する | リンクの `.git/hooks` は、空のうちにコンテナがフックを置けば、注意なしでホストで動いた。書ける `.git` の設定を信じると、コンテナの書いた include でホストのファイル（`~/.ssh` など）を開かされた。visited で読み飛ばすと、git と違う `core.hooksPath` になり、注意を出しそこねた。docker の一時的な失敗だけで「sigil commit も対応していません」と出ると、手動のコミットに流れかねない。`sigil commit` の拒否は以前からの穴だが、今回の注意の文が「sigil commit も対応していません」と案内するので、この PR で直す（利用者の判断）。docker がないときは確かめずに進める（docker なしでもコミットできる設計を保つ） |
| 2026-12-02 | 1 回の確かめで読む設定ファイルを 100 個までにする。同じ場所・同じ理由の「確かめられませんでした」は 1 つにまとめる | コミット後の自動のセキュリティレビューの指摘（MEDIUM）。visited を連なりの中だけにしたので、同じファイルを 2 回ずつ include する形では、深さ 10 で 2^10 回読んでいた。include を書けるのは、読み取り専用の `.git/config` と利用者の全体の設定だけ（書ける `.git` は読まない）なので悪用は難しいが、全体の量に上限を付ける |
| 2026-12-02 | 全体の `secrets.env` には参照（`op://` / `keychain://`）だけを書けることにし、生の値の行はエラーにする（19 章「全体の secrets.env の生の値」） | issue #27（利用者の判断で案 C）。生の値は op run を経由したときだけ環境に入り、`op` のない端末ではホストのシェルの同じ名前の値が代わりに渡っていた。案 A（注意を出して渡さない）は端末ごとに挙動が分かれたまま、案 B（sigil が値を読んで渡す）はホストで値を扱う処理が増えるので採らない。ホストで新しく動かすものはなく、減らす変更なので、設計段階の脅威の洗い出しは行わず、PR の前の `/security-review` で確かめる |
| 2026-12-02 | 全体の `secrets.env` に `op://` で書いた名前は、全体にだけある名前も、全体の値を読み込めたとき（op run で `secrets.env` を渡した inner）だけ渡す。#25 の「全体に負けた名前」の判定はこれに含める | issue #27 の確認中に見つけた同じ原因の穴（利用者の判断で同じ PR に含める）。`op` のない端末では「op:// の参照は読み込みません」と注意を出したあと、`LookupEnv` でホストのシェルの値を渡していた |
| 2026-12-02 | `secrets.env` に `op://` があるか（op run を起動するか、`secrets.env` を op run に渡すか、inner で全体の値を読み込めたとみなすか）は、ファイルの文字列ではなく、読み取った行に `op://` の参照があるかで決める。全体に同じ名前を `op://` と `keychain://` の両方で書いたときは、どの端末でもキーチェーンの値を使う | PR #59 の `/code-review` の指摘。文字列で探すと、コメントの中の `op://`（`examples/global/secrets.env` のコメントを含む）で op run を起動していた。同じ名前を両方に書くと、`op` のない端末だけ、読めたキーチェーンの値を捨てていた（inner ではキーチェーンの値が後に足されて勝つ）。外側と内側のあいだに `secrets.env` を書き換えたときの判定のずれは #60 で扱う |
| 2026-12-04 | Neovim の公式リリースは `tar --no-same-owner --no-same-permissions` で `/opt` に展開する（11 章「イメージに入れるもの」の「Neovim の展開」） | issue #35。GNU tar は root で動くと、アーカイブの所有者と権限をそのまま使う。公式のアーカイブは 1001:1001 で記録されていて、`dev` の UID / GID が 1001 の端末では本体を書き換えられた。書き換えはそのプロジェクトのコンテナに残り、sigil-check は `/opt/` をイメージの場所として信頼して実行する（イメージは変わらないので、ほかのプロジェクトには及ばない）。今のアーカイブの権限は 644 / 755 だけだが、アップストリームしだいにしないため `--no-same-permissions` も付ける（PR の `/code-review` の指摘）。`/opt` と `/usr/local` に `dev` から書き換えられるものがないかの sigil-check での確認と、`dev` の所有の `/usr/local/rustup` は #61 で扱う。ホストで新しく動かすものはないので、設計段階の脅威の洗い出しは行わず、PR の前の `/security-review` で確かめる |
| 2026-12-05 | コンテナを、ラベル付きのプロジェクトごとのネットワーク `<コンテナ名>-net` に入れる。`sigil.layout` を 6 に上げる。ネットワークは `sigil stop` でも消す（ボリュームは残す）。公開したポートへの、ほかのプロジェクトからの通信は塞がず、承認の画面と README で知らせる（26 章） | issue #40。実機（Engine 29.9.3）で、ユーザー定義のネットワークどうしは公開していないポートに届かず、公開したポートはコンテナの IP にも `host.docker.internal` にも届くと確かめた。後者は Docker Desktop 側の機能がないと塞げない。ネットワークには中身がなく、アドレスの枠（既定でおよそ 30 個）には限りがあるので、ボリュームのように残さない。`docker network connect` で既存のコンテナをつなぎ替える案は、作り直しの仕組みがあるので採らない |
| 2026-12-05 | 設計段階のセキュリティレビュー（security-auditor）を受け、既存のコンテナに入る前と `sigil commit` のフックの前に `{{.Networks}}` がプロジェクトのネットワークだけかを確かめる。つながっているコンテナの判定はネットワーク名の完全一致で行い、`docker ps` が失敗したら消さない。承認の画面に公開したポートの注意を出す。ラベルは認証ではない前提、IPv6・DNS の扱い、VPN との重なりを 26 章に書く | M1（layout 6 でもホストでつなぎ替えられると届く。`docker ps` で一緒に読むので呼び出しは増えない）、L1（接頭辞が重なるコンテナ名でネットワークが消えなくなる）、M2（公開したポートは塞げないので、承認のときに知らせる）、L4〜L6。HIGH はなかった |
| 2026-12-05 | `/code-review` を受け、`sigil purge` はネットワークを消せなかったときに知らせ、ボリュームを消せずに止まるときもネットワークは消す。停止中のコンテナの起動に失敗し、ネットワークが消されていれば作り直しを案内する。ネットワークを確かめられないときの見出しを、ボリュームと同じにする | 残ったネットワークはアドレスの枠を使い続けるのに、気づけなかった。`docker network prune` は停止中のコンテナだけがつながったネットワークを消すので、手で消す場合よりも起こりやすい。Docker が止まっているだけなのに、ネットワークの問題に見えていた |
| 2026-12-06 | Claude Code のステータスラインは、sigil-check のサブコマンド `statusline` で出し、神託の `managed-settings.json` から絶対パスで呼んでもらう（27 章） | issue #46（利用者の判断で方法 2）。神託の `statusLine` が効くことを実機で確かめた。イメージの root 所有の場所にあるので、プロジェクトのコードから書き換えられず、全プロジェクト共通の設定からプロジェクトごとに違うものが実行されない。sigil-check はすでにイメージに入っているので Dockerfile も sigil 本体も変えずに済み、`clean` で無害化でき、テストが書ける。ホストで新しく動くものはないので、設計段階のセキュリティのエージェントのレビューは行わない |
| 2026-12-06 | `/code-review` を受け、`sigil-check statusline` で、型の違う項目があっても読めた項目は出す。`used_percentage` は `json.RawMessage` で受けて `strconv.ParseFloat` で読み、切り捨てて出す。古いイメージで `statusLine` を書くと点検が毎回走ることを、README と 27 章で正しく案内する。表示の幅（全角の文字）と、項目名の大文字と小文字を区別しないことは受け入れる（27 章） | 1 つの項目の型の違いで行がまるごと消えていた。`any` では `1e400` が 0% と出た。丸めると 99.5 が 100% になり、止められたように見えた。古いイメージでは GitHub への問い合わせを含む点検が画面の更新のたびに走るのに、「害はない」と書いていた。幅を正しく数えるには標準ライブラリにない幅の表が要る。JSON を作るのは Claude Code で、プロジェクトのコードが入力を作る経路はない |
| 2026-12-06 | `sigil-check statusline` の見た目（色・アイコン・区切り・10 段のゲージと 50%・80% のしきい値）を、利用者がホストで使っているステータスラインに合わせる。現在の位置（`📁` と相対パス）は出さない。% の数字は切り捨てのまま（27 章） | 利用者の判断。ホストのスクリプトを読んで合わせた。色とアイコンは sigil-check の固定の文字で、値は `clean` を通してから挟むので、値から端末の動きは変えられない。現在の位置は issue #46 で出さないと決めていた |
| 2026-12-08 | `sigil-check statusline` の行の先頭に、コンテナの目印 `🐳 sigil`（太字の明るい青、DIM の外）を付ける。ほかの項目が 1 つもないときは目印も出さない（27 章） | 利用者の判断。見た目をホストに合わせたため、いまホストとコンテナのどちらにいるのか分かりにくくなった。背景色ではなく文字色にした（利用者の判断）。目印は sigil-check の固定の文字で、プロジェクトのコードからは変えられない。フォルダ名に同じ文字を入れても、決まった先頭の位置には出ず、紛らわしくなるのもそのコンテナの中だけ |
| 2026-12-08 | `sigil commit` は `commit.gpgSign` を sigil が読み（`--type=bool --default=false`）、true なら `commit-tree` に `-S` だけを付ける。鍵・形式・署名のプログラムは指定も上書きもしない。真偽値として読めない値はエラー。署名するときは刻印の前に承認の画面が出ることを知らせ（Plain でも）、署名に失敗したら `update-ref`・index の整理・push をせずに止める（17 章） | `commit-tree` は `commit.gpgSign` を読まず（git 2.56.1 で確認）、署名の設定があってもコミットに署名が付いていなかった（2026-11-23 の決定の誤り）。設計段階のセキュリティのエージェントのレビュー: 署名のプログラムと鍵は全体の設定と `.git/config` からしか読まれず、作業ツリーの中から読まれる設定は Inspect が、書ける `.git` は 25 章の確かめが拒否するので、コンテナからは選べない。署名するのは確認の画面で見せた tree と銘そのもの。失敗は署名なしで続けず止める（fail closed）。受け入れるリスク: (1) 25 章の「docker に問い合わせられないときは進める」例外では、ホストで動くものに署名のプログラムが加わる（例外そのものは以前から）。(2) 署名の待ちにタイムアウトはない（Ctrl-C で止められ、`update-ref` の前なのでブランチは動かない）。(3) 署名のプログラムの標準エラーは Write ごとに Escape するので、多バイト文字が分かれると U+FFFD に化けるが、C1 などの生のバイトは端末に届かない |
| 2026-12-08 | `/code-review` を受け、`sigil commit` のホストの git に、PATH から空の項目・相対パス・プロジェクトの中を指す項目を外して渡す。`commit.gpgSign` は `Inspect` の直後（フックと確認の前）に読む。署名の失敗では git の標準エラーを繰り返さず、承認の拒否と設定の誤りの両方の対処を示す。テストの git の言葉を `LC_ALL=C` で英語にそろえる（17 章） | `-S` で、ホストの git が署名のプログラムを名前で探して起動するようになった。git は `-C <root>` で動くので、利用者の PATH に `.`・`node_modules/.bin`・空の項目があると、コンテナが作業ツリーに置いたプログラムがホストで動く（実機で再現）。同じ穴は push の `ssh` や filter にもあったので、まとめて塞ぐ。プロジェクトの中に置いた道具を git の中から使えなくなるが、署名・ssh・filter は、ふつうはプロジェクトの外にある。Ctrl-C で止めたときに一時の index が残るのは以前からなので、別の issue にする |
| 2026-12-09 | テストと計画書に生のまま入っていた見えない文字（U+202E、U+2066、U+2069、U+200F、U+061C、U+FEFF）をエスケープに戻し、追跡しているファイルにそれらがないことを Go のテストで確かめる（18 章）。対象は issue の範囲に、Trojan Source の一覧にある U+061C と、見えない U+2060〜U+2064 を足したもの | issue #28（利用者の判断）。issue のあとにも `image/sigilcheck/` のテストなど 4 ファイルに同じ文字が入っており、目で探すだけでは防げなかった。CI の段階ではなく Go のテストにしたのは、手元の `make check` で気づけ、ci.yml と `actions.lock` を変えずに済むため。テストはホストで `git ls-files` を実行するが、sigil 本体ではなく、このリポジトリの開発のときだけ動き、ほかのテストもすでに git を使っているので、設計段階のセキュリティレビューは行わない。追跡していないファイルは読まない（`.env` を開かないため）。印字できる扱いの見えない文字（異体字セレクタ、U+3164 など）は、表示の無害化と同じく #53 で扱う |
| 2026-12-22 | Go を 1.27.5 に上げ、手元では asdf ではなく mise で入れる。版の固定は `.tool-versions` のまま。`go.mod` は `go 1.27` のままにする（18 章） | 定期実行の govulncheck が、1.27.4 の標準ライブラリの脆弱性（GO-2026-7038、GO-2026-7049、GO-2026-7051、GO-2026-7052）で失敗した。どれも 1.27.5 で直っている。mise は利用者の判断で、`.tool-versions` をそのまま読むので、CI の `setup-go` と同じファイルで固定できる。`go.mod` の go の行は下限で、CI と手元の版は `.tool-versions` で決まる |
