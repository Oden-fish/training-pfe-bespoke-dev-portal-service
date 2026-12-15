# training-pfe-bespoke-dev-portal-service

自作の開発者ポータル (Go)

アプリチームが、Kubernetes の API や権限を使わずに、画面か簡単な REST API で自分用の開発環境を作ったり消したりするためのサービスです(勉強会の Ch6)。開発環境の実体は、`training-pfe-platform-apis` の `Environment`(vCluster と与信審査アプリ)です。

- 開発環境 1 つにつき、名前空間 `<NAMESPACE_PREFIX><名前>`(既定は `env-<名前>`)を作り、その中に `Environment` を作ります(vCluster は 1 つの名前空間に 1 つしか置けないため)。
- 消すときは `Environment` だけを消します。中のリソース(vCluster、アプリ、Kafka など)が消えたら、ポータルが名前空間を消します(15 秒ごとに確かめる)。名前空間ごと先に消すと、Kafka のトピックが消えずに止まるためです。
- ポータルが作った名前空間には、ラベル `app.kubernetes.io/managed-by=bespoke-dev-portal-service` を付けます。ポータルは、このラベルの付いた名前空間だけを使い、消します。

| 項目 | 内容 |
|---|---|
| 言語 | Go 1.27(標準ライブラリの `net/http`) |
| アプリのポート | 8084 |
| 依存サービス | Kubernetes API(KinD と Crossplane、`training-pfe-platform-apis` の `Environment`)。`compose.yaml` は使わない |
| 画面 | `internal/server/web/`(HTML、CSS、JavaScript。ビルドの手順は無く、実行ファイルに埋め込む) |
| イメージのビルド | ko |

## 開発環境

標準の開発環境は「Windows の VS Code から Remote-SSH で RHEL 10 のサーバーにつなぎ、その上で Dev Container を動かす」構成です。PC とサーバーの準備は、`training-pfe-workshop` リポジトリの開発環境ガイド(`docs/dev-environment/`)の 1章と 2章を参照してください。この README では、このリポジトリに固有の手順を説明します。

### 1. クローンして Dev Container で開く

サーバーの上でクローンします(`GH_OWNER` は開発環境ガイドの 3.1 で設定した Owner)。

```bash
cd ~/work
gh repo clone "$GH_OWNER/training-pfe-bespoke-dev-portal-service"
```

1. VS Code で **File → Open Folder...** を選び、`~/work/training-pfe-bespoke-dev-portal-service` を開きます。
2. 通知の **Reopen in Container** をクリックします(またはコマンドパレットから **Dev Containers: Reopen in Container**)。
3. 初回はイメージの取得、ツールのインストール、`.devcontainer/post-create.sh`(kind のインストールなど)の実行で数分かかります。Go の拡張機能が gopls などのツールのインストールを求めたら、**Install All** をクリックします。

VS Code のターミナル(コンテナの中)で、ツールが使えることを確認します。

```bash
go version               # go1.27.x
docker version           # Client と Server の両方が表示される(サーバーの Docker Engine を使っている)
kubectl version --client
helm version
kind version
gh auth status           # サーバーでのログインが引き継がれている
```

このサービスは、サーバーの `~/.kube/config`(コンテナの `/home/vscode/.kube/config` にマウントされる)を使って KinD のクラスターに接続します。クラスターは勉強会の Ch6 の手順で用意します。単体テスト(`make test`)には、クラスターは不要です。

### 2. ビルドと単体テスト

```bash
make help    # ターゲットの一覧
make build   # bin/bespoke-dev-portal-service を作る
make test    # 単体テスト(go test)
make lint    # go vet と golangci-lint。フォーマットの指摘があれば make fmt で直す
```

初回の `make lint` は、golangci-lint を `bin/` にインストールするので時間がかかります。Go の module は Docker の volume(`pfe-go-mod-cache`。Go のリポジトリで共通)に保存されるので、コンテナを作り直しても再取得しません。

### 3. ローカルで起動して API を呼ぶ

```bash
make run       # http://localhost:8084 で起動する(ソースを変えたら Ctrl+C で止めて起動し直す)
```

起動すると、kubeconfig の現在のコンテキスト(`KUBE_CONTEXT` で変えられる)のクラスターを使います。ブラウザで http://localhost:8084/ を開くと画面が出ます。別のターミナルから API も呼べます。VS Code で `api/environments.http` を開き、**Send Request** をクリックしても同じです。

```bash
curl -s http://localhost:8084/api/environments
# [{"name":"dev1","app":{"enabled":true},"status":{"ready":true,"namespace":"env-dev1","url":"http://env-dev1.localhost:8080/",...}}]

curl -s -X POST http://localhost:8084/api/environments -H 'Content-Type: application/json' \
  -d '{"name":"dev2","app":{"enabled":true}}'
curl -s -X DELETE http://localhost:8084/api/environments/dev2

curl -s http://localhost:8084/healthz
# {"status":"UP"}
```

### API

| メソッドとパス | 内容 | 主な応答 |
|---|---|---|
| `GET /api/environments` | 開発環境の一覧 | 200 |
| `POST /api/environments` | 開発環境を作る。本文は `{"name": "...", "app": {"enabled": true, "chartVersion": "...", "tags": {"status": "sha-..."}}}`(`app.enabled` を省略すると false で、空のクラスターだけを作る) | 201。入力の誤りは 400、同じ名前があれば 409 |
| `GET /api/environments/{name}` | 1 つの開発環境 | 200。無ければ 404 |
| `DELETE /api/environments/{name}` | 開発環境を消す(消し終わるのを待たない) | 202。無ければ 404 |
| `GET /healthz` | ヘルスチェック | 200 |

名前は英小文字、数字、`-` で 20 文字まで(名前空間やリソースの名前に使うため)。`tags` に書けるサービスは `application`、`status`、`notification`、`portal` です。エラーの本文は `{"error": "..."}` です。

### 4. コンテナイメージを作る

```bash
make image                      # ko でイメージを作り、サーバーの Docker に入れる(push しない)
docker images ko.local/bespoke-dev-portal-service
docker run --rm --network=host ko.local/bespoke-dev-portal-service:sha-<SHA>
```

初回は ko を `bin/` にインストールします。タグは `sha-<コミットの短い SHA>` です。`REGISTRY` を指定すると、そのレジストリに push します(例: `make image REGISTRY=docker.io/<namespace>`)。事前に `docker login` が必要です。

### PC のブラウザで開く

Dev Container の中で起動したアプリ(8084)は、VS Code が PC に転送します。**PORTS** ビューで転送先のアドレスを確認し、ブラウザで開いてください。

## make のターゲット

| ターゲット | 内容 |
|---|---|
| `make help` | ターゲットの一覧を表示する |
| `make build` | コンパイル(`go build`。`bin/` に実行ファイルを作る) |
| `make test` | 単体テスト(`go test ./...`) |
| `make lint` / `make fmt` | 静的解析とフォーマットのチェック / 自動修正(go vet、golangci-lint) |
| `make run` | アプリをローカルで起動する(`go run`) |
| `make image` | コンテナイメージを作る(ko)。`REGISTRY` を指定すると push する |
| `make clean` | `bin/`(実行ファイルと開発ツール)を消す |

依存サービスは KinD のクラスターなので、`make deps-up` などのターゲットはありません。

## ディレクトリ構成

```
.devcontainer/                   Dev Container の定義と、初回に実行するスクリプト
api/                             動作確認用の .http ファイル
cmd/bespoke-dev-portal-service/  main パッケージ(起動と終了の処理)
internal/environments/           開発環境(Environment と名前空間)の作成、一覧、削除、片付け(client-go の dynamic client)
internal/server/                 HTTP のハンドラーとテスト
internal/server/web/             画面(実行ファイルに埋め込む)
.golangci.yml                    golangci-lint の設定
Makefile                         共通のターゲット(CI も同じターゲットを呼ぶ)
```

Go の module のパスは `training-pfe/bespoke-dev-portal-service` です。GitHub の Owner に依存しないように、ホスト名を含めていません(このリポジトリをほかのリポジトリから import することはない前提)。

## 設定

| 設定 | 既定値 | 上書きする環境変数 |
|---|---|---|
| ポート | `8084` | `PORT` |
| 開発環境の名前空間の名前の前に付ける文字列 | `env-` | `NAMESPACE_PREFIX` |
| 使う kubeconfig のコンテキスト(クラスターの外で動かすとき) | 現在のコンテキスト | `KUBE_CONTEXT` |

クラスターの中(Pod)で動かすときは、ServiceAccount の権限を使います。要る権限(名前空間の作成と削除、`Environment` の作成と削除など)は、`training-pfe-platform-gitops` の `bootstrap/templates/dev-portal.yaml` にあります。

## バージョン

ツールのバージョンは `training-pfe-workshop` の `versions.env` に合わせています。変えるときは、次のファイルをそろえて更新してください。

| 対象 | ファイル |
|---|---|
| Go(必要な最低のバージョン) | `go.mod` |
| golangci-lint、ko | `Makefile` |
| Go の Dev Container のイメージ、kubectl、Helm、GitHub CLI | `.devcontainer/devcontainer.json` |
| kind | `.devcontainer/post-create.sh` |
