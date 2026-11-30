<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Docker で Tomoshibi を始める

> **下書き（プレビュー版向け）です。** 「（準備中）」と書いた手順は、まだできあがっていない機能に関わるもので、今は使えません。

Docker を使って、自分のパソコンやサーバーで Tomoshibi を動かす手順です。
コマンドは、そのままコピーして貼り付けて使えます。

## Docker とは

Docker は、アプリと、そのアプリが動くのに必要なものを「コンテナ」という箱にまとめて、どのパソコンでも同じように動かせるようにする仕組みです。

## 用意するもの

- Docker が使えるパソコン
  - Windows・Mac: [Docker Desktop](https://www.docker.com/products/docker-desktop/) をインストールします。
  - Linux: Docker Engine と Docker Compose プラグインをインストールします。
- Git（Tomoshibi のソースコードを取ってくるのに使います）
- ディスクの空き 3 GB くらい（最初にイメージを作るときに使います）
- パソコンの 80 番ポートが空いていること（デバイスは 80 番ポートにデータを送ってきます）

コマンドは、Windows では「PowerShell」、Mac では「ターミナル」を開いて入力します。

準備ができているか確かめます。どちらもバージョン番号が表示されれば OK です。

```sh
docker --version
docker compose version
```

## 1. Tomoshibi を手に入れる

（準備中）リポジトリはまだ公開前です。公開後は、次のコマンドで手に入ります。

```sh
git clone https://github.com/shunnag/tomoshibi.git
cd tomoshibi/deploy/compose
```

このあとのコマンドは、すべてこの `deploy/compose` フォルダーの中で実行します。

## 2. 起動する

```sh
docker compose up -d --build
```

- 1 回目は Tomoshibi のイメージ（コンテナのもと）を作るので、数分かかります。
- `-d` は「裏で動かし続ける」という意味です。ターミナルを閉じても Tomoshibi は止まりません。

## 3. 動いているか確かめる

```sh
docker compose ps
```

`STATUS` の欄が `Up ... (healthy)` になっていれば正常です。
起動した直後は `(health: starting)` と表示されます。30 秒ほど待ってから、もう一度確かめてください。

ブラウザーで <http://localhost/healthz> を開いて `ok` と表示されれば、Tomoshibi は動いています。

## 4. 画面を開く

ブラウザーで <http://localhost/> を開きます。

同じネットワークにある別のパソコンやスマートフォンからは、`http://<このパソコンの IP アドレス>/` で開けます。
IP アドレスは次のように調べます。

| パソコン | コマンド | 見るところ |
|---|---|---|
| Windows | `ipconfig` | 「IPv4 アドレス」の行 |
| Mac（Wi-Fi） | `ipconfig getifaddr en0` | 表示された数字 |
| Linux | `hostname -I` | 最初の数字 |

（準備中）今のプレビュー版の画面は仮のものです。グラフの表示などの画面の機能は、これからのバージョンで使えるようになります。
管理者アカウントの作成と、チャネルの作成や取り込みは、今はコマンドで行います（[Ambient からの移行](migration.md#2-ユーザーを作りチャネルを取り込む) を参照）。

## 5. デバイスからデータを送る

デバイスの送信先をこのパソコンに切り替える方法は、[Ambient からの移行](migration.md#3-デバイスの送信先を-tomoshibi-に向ける) で説明しています。

デバイスがデータを送ってくるのは 80 番ポートです。パソコンのファイアウォールで、80 番ポートへの接続を許可しておいてください。

## LAN の中で HTTPS を使う（自己署名証明書）

家や会社の LAN の中だけで使う場合も、画面を HTTPS（`https://`）で開けるようにできます。
インターネットに公開するサーバーで、自分のドメインと正式な証明書を使う方法は [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md) を見てください。

ここでは、Tomoshibi が自分で証明書を作ります（自己署名証明書）。誰も保証していない証明書なので、ブラウザーは警告を表示します（あとで説明します）。
デバイスからの送信は、今までどおり 80 番ポートの HTTP のままで変わりません。

1. 4 節の方法で、このパソコンの IP アドレスを調べます。ここでは `192.168.1.10` とします。
2. `compose.yaml` と同じフォルダー（`deploy/compose`）に、`compose.override.yaml` という名前で、次の内容のファイルを作ります。`192.168.1.10` は自分の IP アドレスに変えてください。

   ```yaml
   services:
     tomoshibi:
       ports:
         - "443:8443"
       command: ["serve", "--listen", ":8080", "--data", "/data",
                 "--tls-listen", ":8443", "--tls-mode", "selfsigned",
                 "--tls-domain", "192.168.1.10", "--tls-domain", "localhost"]
   ```

   Windows ではメモ帳に貼り付けて、「ファイルの種類」を「すべてのファイル」にしてから `compose.override.yaml` という名前で保存します。
   Mac と Linux では、次のコマンドでも作れます（2 か所の `192.168.1.10` を先に書きかえてから貼り付けます）。

   ```sh
   cat > compose.override.yaml <<'EOF'
   services:
     tomoshibi:
       ports:
         - "443:8443"
       command: ["serve", "--listen", ":8080", "--data", "/data",
                 "--tls-listen", ":8443", "--tls-mode", "selfsigned",
                 "--tls-domain", "192.168.1.10", "--tls-domain", "localhost"]
   EOF
   ```

3. 起動し直します。`docker compose` は `compose.override.yaml` を自動で読み込みます。

   ```sh
   docker compose up -d
   ```

4. ブラウザーで `https://192.168.1.10/` を開きます。`http://192.168.1.10/` で開いた場合も、自動で `https://` に切りかわります。

### ブラウザーの警告について

初めて開くと、次のような警告が表示されます。

| ブラウザー | 表示 | 進み方 |
|---|---|---|
| Chrome・Edge | 「この接続ではプライバシーが保護されません」 | 「詳細設定」→「192.168.1.10 にアクセスする（安全ではありません）」 |
| Firefox | 「警告: 潜在的なセキュリティリスクあり」 | 「詳細情報」→「危険性を承知で続行」 |
| Safari | 「この接続はプライベートではありません」 | 「詳細を表示」→「このWebサイトを閲覧」 |

Tomoshibi が自分で作った証明書を、ブラウザーが知らないために出る警告です。
アドレス欄が自分の LAN の中の Tomoshibi（`https://192.168.1.10/` など）になっていることを確かめてから進んでください。
ほかのサイトでこの警告が出たときは、進まないでください。

警告を出さないようにしたいときは、証明書のファイルを取り出して、パソコンやスマートフォンに「信頼する証明書」として登録します（やり方は OS ごとに違います）。

```sh
docker run --rm -v tomoshibi-data:/data:ro alpine:3 cat /data/tls/selfsigned-cert.pem > tomoshibi-cert.pem
```

### 知っておくこと

- 証明書はデータのボリュームに保存され、約 2 年 3 か月（825 日）使えます。期限の 30 日前になると、Tomoshibi が自動で作り直します（作り直すと、ブラウザーでもう一度警告が出ます）。
- IP アドレスが変わったときは、`compose.override.yaml` の `--tls-domain` を新しいアドレスに変えて `docker compose up -d` を実行します。証明書が作り直されます。
- `http://` のまま画面を使いたいときは、`command` の最後に `"--tls-redirect-ui=false"` を足します。
- HSTS（`--tls-hsts`）は、自己署名証明書ではオンにしないでください。オンにすると、ブラウザーが警告の画面から先に進めなくなります。
- 443 番ポートをほかのソフトが使っていると起動できません。その場合は `"443:8443"` を `"8443:8443"` に変え、`command` の最後に `"--public-url", "https://192.168.1.10:8443"` を足して、`https://192.168.1.10:8443/` で開きます。
- やめるときは、`compose.override.yaml` を消してから `docker compose up -d` を実行します。

## 止める・もう一度動かす

止めます（データは残ります）。

```sh
docker compose down
```

もう一度動かします。

```sh
docker compose up -d
```

> **注意:** `docker compose down -v` のように `-v` を付けると、データ（ボリューム）まで消えます。ふだんは付けないでください。

パソコンを再起動したときは、Docker が起動すると Tomoshibi も自動で動き出します。
Docker Desktop を使っている場合は、パソコンにログインしたときに Docker Desktop が自動で起動するように設定しておきます。
`docker compose down` で止めた場合は、次に `docker compose up -d` を実行するまで動きません。

## 様子を見る（ログ）

```sh
docker compose logs --tail 50
```

## 新しいバージョンにする（アップデート）

先に、次の節の手順でバックアップを取っておくと安心です。

ソースコードから作っている場合は、次のコマンドで更新します。データ（ボリューム）はそのまま引き継がれます。

```sh
git pull
docker compose up -d --build
```

（準備中）公開イメージを使う場合: 最初のリリースのあと、`.env.example` を `.env` という名前でコピーし、`TOMOSHIBI_IMAGE` の行の先頭の `#` を消すと、次のコマンドで更新できるようになります。

```sh
docker compose pull
docker compose up -d
```

## データのバックアップと復元

Tomoshibi のデータは、Docker の「ボリューム」`tomoshibi-data` に保存されています。
次の手順で、今いるフォルダーに `tomoshibi-backup.tar.gz` というファイルを作ります。
コピーには小さな Linux のイメージ `alpine` を使います（1 回目だけダウンロードされます）。

### バックアップ

```sh
docker compose stop
docker run --rm -v tomoshibi-data:/data:ro -v "${PWD}:/backup" alpine:3 tar czf /backup/tomoshibi-backup.tar.gz -C /data .
docker compose start
```

- いったん止めてからコピーするのは、書き込みの途中のデータが混ざらないようにするためです。
- できたファイルは日付の入った名前に変えて、USB メモリや NAS など、別の場所にも保存しておきましょう。
- Windows では PowerShell で実行してください（コマンドプロンプトでは `${PWD}` が使えません）。

（準備中）Tomoshibi 自身による自動バックアップは、これからのバージョンで追加します。

### 復元（バックアップから戻す）

今のデータは消えて、バックアップの中身に置きかわります。
1 行目で今のデータを消すので、`tomoshibi-backup.tar.gz` が今いるフォルダーにあることを確かめてから実行してください。

```sh
docker compose down -v
docker compose up --no-start
docker run --rm -v tomoshibi-data:/data -v "${PWD}:/backup:ro" alpine:3 tar xzf /backup/tomoshibi-backup.tar.gz -C /data
docker compose start
```

## うまくいかないとき

- **`port is already allocated` や `address already in use` と表示される**: ほかのソフト（Web サーバーなど）が 80 番ポートを使っています。そのソフトを止めてから、もう一度起動してください。
  画面を試しに見るだけなら、`compose.yaml` の `"80:8080"` を `"8080:8080"` に変えると、<http://localhost:8080/> で開けます。ただし、デバイスからの受信には 80 番ポートが必要です。
- **`docker compose ps` で `unhealthy` と表示される**: `docker compose logs --tail 50` でエラーの内容を確かめてください。
- **Linux で `permission denied`（`docker.sock`）と表示される**: 次のコマンドで自分のユーザーを docker グループに入れ、いったんログアウトしてからログインし直します。

  ```sh
  sudo usermod -aG docker $USER
  ```

## すべて削除する

Tomoshibi のコンテナ、イメージ、データをすべて消します。**データも消えるので注意してください。**

```sh
docker compose down -v --rmi all
```

## 関連する手引き

- [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md)
- [Raspberry Pi で Tomoshibi を動かす](quickstart-raspberrypi.md)
- [Ambient からの移行](migration.md)
