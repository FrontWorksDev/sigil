package app

import (
	"github.com/FrontWorksDev/sigil/internal/docker"
	"github.com/FrontWorksDev/sigil/internal/project"
)

func stop(d Deps, client docker.Client, p project.Project) error {
	st, _, err := client.Inspect(p.ContainerName)
	if err != nil {
		return lore("領域の様子を確かめられません", err)
	}
	if st == docker.Missing {
		info(d, "領域 %s はありません", p.ContainerName)
	} else {
		if err := client.Remove(p.ContainerName); err != nil {
			return loref("領域を解除できませんでした", "%s を削除できませんでした: %w", p.ContainerName, err)
		}
		info(d, "領域 %s を解除しました", p.ContainerName)
	}
	// ネットワークは中身がなく、アドレスの枠には限りがあるので、stop でも消す（26 章）。
	// 消せなくても、stop の目的は果たしているので黙る（次に作るときに確かめ直す）
	removeProjectNetwork(client, p)
	// プロジェクトごとのボリュームは消さない（間違えて stop しても、キャッシュやインストールしたものが消えないように）。
	// 残っていれば消し方を知らせる。確かめられなくても、stop の目的は果たしているので黙る
	if hasProjectVolumes(client, p) {
		info(d, "領域の残響は残しています。消すときは sigil purge")
	}
	return nil
}

// hasProjectVolumes は、sigil purge で消せるボリューム（名前とラベルの両方が合うもの）があるかを返す。
// 確かめられなければ false。名前だけで判断すると、purge が消さないものでも purge を勧めてしまう。
func hasProjectVolumes(client docker.Client, p project.Project) bool {
	for _, v := range docker.ProjectVolumes(p.ContainerName) {
		if o, err := ownVolume(client, v.Name, p.Root); err == nil && o == volMine {
			return true
		}
	}
	return false
}

// removeProjectNetwork は、プロジェクトごとのネットワーク（26 章）を、このプロジェクトのもので
// （名前とラベルの両方が合う）、つながっているコンテナが 1 つもないときだけ消す。
// コンテナを消したあとに呼ぶこと。消さなかった理由を返す（stop は黙り、purge は知らせる）。
//
// 停止中のコンテナだけがつながったネットワークも docker network rm は消してしまい、そのコンテナは
// 起動できなくなるので、つながっているコンテナがあれば（確かめられなくても）消さない。
func removeProjectNetwork(client docker.Client, p project.Project) netResult {
	name := docker.NetworkName(p.ContainerName)
	exists, err := client.NetworkExists(name)
	if err != nil {
		return netFailed
	}
	if !exists {
		return netMissing
	}
	got, ok, err := client.NetworkProject(name)
	if err != nil {
		return netFailed
	}
	if !ok || got != p.Root {
		return netForeign
	}
	if inUse, err := client.NetworkInUse(name); err != nil || inUse {
		return netFailed
	}
	if err := client.RemoveNetwork(name); err != nil {
		return netFailed
	}
	return netRemoved
}

type netResult int

const (
	netMissing netResult = iota // ない
	netRemoved
	netForeign // ラベルが違う・ない
	netFailed  // 確かめられない・つながっているコンテナがある・消せなかった
)
