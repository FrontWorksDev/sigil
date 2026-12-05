package docker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/FrontWorksDev/sigil/internal/runner"
)

// NetworkName は、プロジェクトごとのネットワークの名前を返す（設計書 26 章）。
//
// 既定の bridge では、コンテナ同士の通信が許されていて、あるプロジェクトのコードが、ほかのプロジェクトの
// コンテナで 0.0.0.0 で待ち受けているもの（認証のない開発サーバー・DB、デバッガ、MCP サーバー）に
// 接続できた（issue #40）。ユーザー定義のネットワークどうしは、公開していないポートに届かない（実機で確かめた）。
// コンテナ名は [A-Za-z0-9_.-] だけで "-" を含むので、ネットワークの ID（16 進）の前方一致と取り違えない。
func NetworkName(container string) string {
	return container + "-net"
}

// ForeignNetworkError は、プロジェクトごとのネットワークの名前のものがあるのに、ラベルがこのプロジェクトのものではないこと。
// 名前は外から来うる文字列なので、表示する側でエスケープすること。
type ForeignNetworkError struct {
	Name string
}

func (e *ForeignNetworkError) Error() string {
	return "ネットワーク " + e.Name + " は、このプロジェクトのために sigil が作ったものではありません。docker network inspect で確かめてから docker network rm で消してください"
}

// NetworkCreateError は、プロジェクトごとのネットワークを作れなかったこと（アドレスの枠を使い切ったなど）。
// docker に問い合わせられない・ラベルを読めないときと分けて、案内の見出しを変えるために使う。
// Err は docker の標準エラーを含みうるので、表示する側でエスケープすること。
type NetworkCreateError struct {
	Name string
	Err  error
}

func (e *NetworkCreateError) Error() string {
	return "ネットワーク " + e.Name + " を作れません（" + e.Err.Error() + "）"
}

func (e *NetworkCreateError) Unwrap() error { return e.Err }

// EnsureNetwork は、プロジェクトごとのネットワークを用意する。なければラベル付きで作り、
// あればラベルがこのプロジェクトのものかを確かめる。docker run の前に呼ぶこと。
//
// ラベルが違う・ないネットワークは使わずに *ForeignNetworkError を返す。別のプロジェクトのネットワークに
// つなぐと、そのコンテナと同じネットワークに入り、公開していないポートにも届いてしまうため。
func (c Client) EnsureNetwork(container, projectRoot string) error {
	name := NetworkName(container)
	exists, err := c.NetworkExists(name)
	if err != nil {
		return err
	}
	if !exists {
		if err := c.CreateNetwork(name, projectRoot); err != nil {
			// docker network create は、同じ名前があると失敗する（docker volume create と違う）。
			// 2 つのペインが同時に作ると片方が失敗するので、確かめ直して、あればラベルの確かめに進む
			again, aerr := c.NetworkExists(name)
			if aerr != nil {
				return aerr
			}
			if !again {
				return &NetworkCreateError{Name: name, Err: err}
			}
		}
	}
	got, ok, err := c.NetworkProject(name)
	if err != nil {
		return err
	}
	if !ok || got != projectRoot {
		return &ForeignNetworkError{Name: name}
	}
	return nil
}

// NetworkExists は、名前が完全に一致するネットワークがあるかを返す（resourceExists）。
func (c Client) NetworkExists(name string) (bool, error) {
	return c.resourceExists("network", name)
}

// NetworkProject は、ネットワークのラベル sigil.project の値を返す（resourceProject）。ラベルがなければ ok は false。
func (c Client) NetworkProject(name string) (value string, ok bool, err error) {
	return c.resourceProject("network", "ネットワーク", name)
}

// CreateNetwork は、ラベル sigil.project=<projectRoot> を付けて bridge のネットワークを作る。
//
// ラベルは argv の 1 要素として渡るので、パスのカンマや = は解釈されない。
// docker の標準エラーはためておき、失敗したときだけエラーに添える。2 つのペインが同時に作ったときの
// 「already exists」は、呼ぶ側が確かめ直して進むので、見せると紛らわしい。アドレスの枠を使い切ったときなどは、
// docker の文がないと原因が分からないので添える。
func (c Client) CreateNetwork(name, projectRoot string) error {
	var stderr bytes.Buffer
	args := []string{"network", "create", "--driver", "bridge", "--label", ProjectLabel + "=" + projectRoot, name}
	if err := c.R.Run("docker", args, runner.Opts{Stderr: &stderr}); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("%s: %w", msg, err)
		}
		return err
	}
	return nil
}

// NetworkInUse は、ネットワークにつながっているコンテナ（停止中のものを含む）があるかを返す。
// 確かめられなければエラーを返すので、呼ぶ側は消さない。
//
// docker network rm は、動いているコンテナがつながっていれば断るが、停止中のコンテナだけなら消してしまい、
// そのコンテナは（同じ名前で作り直しても）起動できなくなる（実機で確かめた）。消す前にこれで確かめる。
// network= の絞り込みは名前の部分一致のおそれがあるので、絞り込んだうえで、各コンテナのネットワークの一覧
// （カンマ区切り）を Go の側で完全一致で比べる。sigil-foo と sigil-foo-1a2b3c4d のように、コンテナ名が
// 互いの接頭辞になりうるので、部分一致のままだとネットワークがいつまでも消えないことがある。
func (c Client) NetworkInUse(name string) (bool, error) {
	var out bytes.Buffer
	args := []string{"ps", "-a", "--filter", "network=" + name, "--format", "{{.Networks}}"}
	if err := c.R.Run("docker", args, runner.Opts{Stdout: &out}); err != nil {
		return false, fmt.Errorf("ネットワーク %s を使っているコンテナを確かめられません（%w）", name, err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if slices.Contains(strings.Split(line, ","), name) {
			return true, nil
		}
	}
	return false, nil
}

// RemoveNetwork はネットワークを消す。
//
// -f は付けない（docker network rm に -f はあるが、つながったコンテナを切り離すため）。
// docker の標準エラーは捨てる。呼ぶ側は失敗しても終了しない（stop・purge の目的は果たしている）。
func (c Client) RemoveNetwork(name string) error {
	return c.R.Run("docker", []string{"network", "rm", name}, runner.Opts{})
}

// resourceExists は、名前が完全に一致するボリューム・ネットワーク（kind）があるかを返す。
//
// docker <kind> inspect は、ないときも docker が使えないときも失敗するので、
// あるかどうかの判定には使わない（失敗を「ない」とすると、Docker Desktop が止まっているときに作りに行く）。
// docker <kind> ls なら、なければ成功して何も出さず、docker の異常は終了コードで分かる。
// name= の絞り込みは部分一致なので、行ごとに完全一致を比べる。
func (c Client) resourceExists(kind, name string) (bool, error) {
	var out bytes.Buffer
	args := []string{kind, "ls", "--filter", "name=" + name, "--format", "{{.Name}}"}
	if err := c.R.Run("docker", args, runner.Opts{Stdout: &out}); err != nil {
		return false, fmt.Errorf("docker に接続できません。Docker Desktop が起動しているか確認してください（%w）", err)
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if line == name {
			return true, nil
		}
	}
	return false, nil
}

// resourceProject は、ボリューム・ネットワーク（kind。label は表示用の名前）のラベル sigil.project の値を返す。
// ラベルがなければ ok は false。
//
// 値は余白を取り除かずに返す。呼ぶ側はプロジェクトのパスとバイトの完全一致で比べること。
// 末尾が空白・改行のパスと、それがないパスを同じものとみなすと、別のプロジェクトのものを
// このプロジェクトのものとして使ったり消したりしうる（docker <kind> ls --filter label= は値の余白を
// 取り除くので、選ぶのにも使わない）。
func (c Client) resourceProject(kind, label, name string) (value string, ok bool, err error) {
	var out bytes.Buffer
	args := []string{kind, "inspect", "--format", "{{json .Labels}}", name}
	if err := c.R.Run("docker", args, runner.Opts{Stdout: &out}); err != nil {
		return "", false, fmt.Errorf("%s %s のラベルを読めません（%w）", label, name, err)
	}
	var labels map[string]string
	// JSON の外側の改行（docker の出力の末尾）だけを除く。値の中の余白は JSON の文字列の中にあるので残る
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &labels); err != nil {
		return "", false, fmt.Errorf("%s %s のラベルを読めません（%w）", label, name, err)
	}
	value, ok = labels[ProjectLabel]
	return value, ok, nil
}
