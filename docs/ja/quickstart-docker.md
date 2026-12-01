<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Docker で Tomoshibi を始める

Docker を使って、自分のパソコンやサーバーで Tomoshibi を動かす手順です。
コマンドは、そのままコピーして貼り付けて使えます。

## Docker とは

Docker は、アプリと、そのアプリが動くのに必要なものを「コンテナ」という箱にまとめて、どのパソコンでも同じように動かせるようにする仕組みです。

## 用意するもの

- Docker が使えるパソコン
  - Windows・Mac: [Docker Desktop](https://www.docker.com/products/docker-desktop/) をインストールします。
  - Linux: Docker Engine と Docker Compose プラグインをインストールします。
- Git（Tomoshibi の設定ファイル一式を取ってくるのに使います）
- ディスクの空き 3 GB くらい（イメージを自分で作るときに使います）
- パソコンの 80 番ポートが空いていること（デバイスは 80 番ポートにデータを送ってきます）

コマンドは、Windows では「PowerShell」、Mac では「ターミナル」を開いて入力します。

準備ができているか確かめます。どちらもバージョン番号が表示されれば OK です。

```sh
docker --version
docker compose version
```

## 1. Tomoshibi を手に入れる

```sh
git clone https://github.com/shunnag/tomoshibi.git
cd tomoshibi/deploy/compose
```

このあとのコマンドは、すべてこの `deploy/compose` フォルダーの中で実行します。

### 公開イメージを使う（おすすめ）

Tomoshibi のイメージ（コンテナのもと）は、リリースごとに公開されています。公開イメージを使うと、自分でイメージを作る時間（数分〜数十分）がかかりません。
設定ファイル `.env` を作ります。

```sh
cp .env.example .env
```

`.env` をメモ帳などのエディターで開き、次の行の先頭の `#` を消して保存します。

```text
TOMOSHIBI_IMAGE=ghcr.io/shunnag/tomoshibi:latest
```

`.env` を作らないときは、このフォルダーのソースコードからイメージを作ります（1 回目は数分かかります）。

> **お知らせ:** Tomoshibi は最初のリリースの準備中です。公開イメージがまだないときは、`TOMOSHIBI_IMAGE` の行の `#` を消さずに（または `.env` を作らずに）進み、ソースコードからイメージを作ります。

## 2. 起動する

```sh
docker compose up -d
```

- 公開イメージを使う場合は、1 回目にイメージをダウンロードします。
- `.env` を作らなかった場合は、1 回目にイメージを作ります。
- `-d` は「裏で動かし続ける」という意味です。ターミナルを閉じても Tomoshibi は止まりません。

## 3. 動いているか確かめる

```sh
docker compose ps
```

`STATUS` の欄が `Up ... (healthy)` になっていれば正常です。
起動した直後は `(health: starting)` と表示されます。30 秒ほど待ってから、もう一度確かめてください。

ブラウザーで <http://localhost/healthz> を開いて `ok` と表示されれば、Tomoshibi は動いています。

## 4. 最初のログイン（管理者を作る）

最初に起動したとき、Tomoshibi は 1 回だけ使える「セットアップコード」をログに書き出します。次のコマンドで表示します。

Mac・Linux:

```sh
docker compose logs | grep setup_code
```

Windows（PowerShell）:

```powershell
docker compose logs | Select-String setup_code
```

次のような行が表示されます。`setup_code=` のあとの文字（例の `ABCD-EFGH-JKMN-PQRS-TUVW` の部分。実際は毎回違います）がセットアップコードです。

```text
tomoshibi-1  | time=... level=WARN msg="first-run setup: ..." setup_code=ABCD-EFGH-JKMN-PQRS-TUVW url=http://localhost:8080/setup file=/data/setup-code.txt
```

ログ全体（`docker compose logs`）には、`server.public_url is not set although other hosts can reach this server` という行も出ます。画面の正式なアドレス（`server.public_url`）がまだ決まっていない、という注意です。試すだけなら、`localhost` や IP アドレスで開けば、このままで使えます。続けて使うときは、決めておくのがおすすめです（[5 節](#画面の正式なアドレスを決めるserverpublic_url)）。

ログの中の `url=` はコンテナの中の番号（8080）です。パソコンのブラウザーでは、次のアドレスを使います。

1. ブラウザーで <http://localhost/> を開きます。「初期セットアップ」の画面が表示されます。
2. 「セットアップコード」に、さきほどのコードを入力します。
3. 管理者の「メールアドレス」「パスワード」「パスワード（確認）」を入力します。パスワードは 8 文字以上で、メールアドレスと同じものは使えません。「表示名（任意）」は空欄でもかまいません。
4. 「タイムゾーン」は、日本で使うなら `Asia/Tokyo` のままにします。
5. 「地図の背景」は、はじめは「OpenStreetMap を使う」が選ばれています。インターネットにつながらない場所で使うときは、「使わない（インターネットにつながない環境向け）」を選びます。
6. 「管理者アカウントを作成」を押します。

作成すると、そのままログインした状態になり、「マイチャネル」の画面が表示されます。セットアップコードは、この 1 回で使えなくなります。

![初期セットアップの画面](../images/01-setup.png)

ログが流れてしまってコードが見つからないときは、データの中の `setup-code.txt` を表示します。

```sh
docker run --rm -v tomoshibi-data:/data:ro alpine:3 cat /data/setup-code.txt
```

## 5. ほかのパソコンやスマートフォンから開く

同じネットワークにある別のパソコンやスマートフォンからは、`http://<このパソコンの IP アドレス>/` で開けます。
IP アドレスは次のように調べます。

| パソコン | コマンド | 見るところ |
|---|---|---|
| Windows | `ipconfig` | 「IPv4 アドレス」の行 |
| Mac（Wi-Fi） | `ipconfig getifaddr en0` | 表示された数字 |
| Linux | `hostname -I` | 最初の数字 |

デバイスの送信先もこの IP アドレスにするので、ルーターの設定で、このパソコンにいつも同じ IP アドレスを割り当てておきます（「DHCP 固定割り当て」「IP アドレス予約」などと呼ばれます）。

### 画面の正式なアドレスを決める（server.public_url）

画面の正式なアドレス（`server.public_url`）を決めていない間は、最初のセットアップ（管理者を作る）を、IP アドレスか `localhost` で開いたときだけ完了できます。`http://my-pc.local/` のような名前で開くと、「このアドレスではセットアップできません。」と表示されます。IP アドレスで開き直してください。

ほかのパソコンからつながるように使い続けるときは、`server.public_url` を決めておくことをおすすめします（「管理」→「システム」にも、決めるように表示されます）。いつも IP アドレスで開くならその IP アドレス（例: `http://192.168.1.10`）を、名前で開きたいならその名前を決めます。
`deploy/compose` フォルダーに `compose.override.yaml` を作り、次のように書いてから `docker compose up -d` を実行します（`http://my-pc.local` は、ブラウザーで開くアドレスに変えます。80 番以外のポートで開くときは、`:8080` のようにポート番号まで書きます）。

```yaml
services:
  tomoshibi:
    environment:
      TOMOSHIBI_SERVER_PUBLIC_URL: "http://my-pc.local"
```

すでに `compose.override.yaml` があるとき（下の「LAN の中で HTTPS を使う」の設定など）は、同じファイルの `tomoshibi:` の下に `environment:` の 2 行を書き足します。

決めたあとは、画面をいつもそのアドレスで開きます。ほかのアドレス（IP アドレスや `localhost`）で開くと、ログインや保存のときに「この操作は許可されていません。」と表示されます。くわしくは [運用ガイド](operations.md#4-設定を変える環境変数設定ファイル) を見てください。

## 6. 使い始める

- チャネルを作り、デバイスからデータを送る: [使い方](guide.md)
- Ambient で使っていたチャネルを、同じ番号とキーで取り込む: [Ambient からの移行](migration.md)

デバイスがデータを送ってくるのは 80 番ポートです。パソコンのファイアウォールで、80 番ポートへの接続を許可しておいてください。

## LAN の中で HTTPS を使う（自己署名証明書）

家や会社の LAN の中だけで使う場合も、画面を HTTPS（`https://`）で開けるようにできます。
インターネットに公開するサーバーで、自分のドメインと正式な証明書を使う方法は [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md) を見てください。

ここでは、Tomoshibi が自分で証明書を作ります（自己署名証明書）。誰も保証していない証明書なので、ブラウザーは警告を表示します（あとで説明します）。
デバイスからの送信は、今までどおり 80 番ポートの HTTP のままで変わりません。

1. 5 節の方法で、このパソコンの IP アドレスを調べます。ここでは `192.168.1.10` とします。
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

先に、管理画面でバックアップを取っておくと安心です（[運用ガイド](operations.md#1-バックアップ)）。

公開イメージを使っている場合:

```sh
docker compose pull
docker compose up -d
```

ソースコードからイメージを作っている場合:

```sh
git pull
docker compose up -d --build
```

どちらも、データ（ボリューム）はそのまま引き継がれます。

## バックアップと復元

Tomoshibi のデータは、Docker の「ボリューム」`tomoshibi-data` に保存されています。

- バックアップは、管理画面の「管理」→「バックアップ」→「今すぐバックアップ」で作り、「ダウンロード」でパソコンに保存します。ダウンロードしたファイルには、データベースと、このサーバーの鍵のファイル `secrets.key` が入っています（[`secrets.key` について](operations.md#secretskey-について)）。
- 復元（バックアップから戻す）の手順は、[運用ガイドの「復元」](operations.md#docker-の場合) にあります。今のボリュームはそのままにして、新しいボリュームに戻してから切りかえるので、途中でうまくいかなくても今のデータは消えません。
- `docker compose down -v` でボリュームを消してから戻す、という手順は使わないでください。バックアップのファイルが壊れていたときに、データがなくなります。

## うまくいかないとき

- **`port is already allocated` や `address already in use` と表示される**: ほかのソフト（Web サーバーなど）が 80 番ポートを使っています。そのソフトを止めてから、もう一度起動してください（[困ったとき](faq.md#80-番ポートが使えない)）。
  画面を試しに見るだけなら、80 番の代わりに 8080 番を使えます。`compose.yaml` は書きかえずに（`git pull` のときにぶつかるため）、同じフォルダーに `compose.override.yaml` を作って次のように書き、`docker compose up -d` を実行すると、<http://localhost:8080/> で開けます。ただし、デバイスからの受信には 80 番ポートが必要です。

  ```yaml
  services:
    tomoshibi:
      ports: !override
        - "8080:8080"
  ```

  - `!override` は、`compose.yaml` の `"80:8080"` をこの行で置きかえる、という意味です。付けないと、80 番も使おうとして同じエラーになります。Docker Compose 2.24 以降で使えます（`docker compose version` で確かめます）。
  - すでに `compose.override.yaml` に `ports:` があるとき（「LAN の中で HTTPS を使う」の設定など）は、その `ports:` を `ports: !override` に変えて、`- "8080:8080"` の行を足します（`"443:8443"` の行は残します）。
  - 80 番に戻すときは、この `ports:` の部分を消して、`docker compose up -d` を実行します。
- **`docker compose ps` で `unhealthy` と表示される**: `docker compose logs --tail 50` でエラーの内容を確かめてください。
- **Linux で `permission denied`（`docker.sock`）と表示される**: 次のコマンドで自分のユーザーを docker グループに入れ、いったんログアウトしてからログインし直します。

  ```sh
  sudo usermod -aG docker $USER
  ```

- そのほかは [困ったとき（FAQ）](faq.md) を見てください。

## すべて削除する

Tomoshibi のコンテナ、イメージ、データをすべて消します。**データも消えるので注意してください。**

```sh
docker compose down -v --rmi all
```

復元で新しいボリュームに切りかえていた場合、そのボリュームと古いボリュームは `down -v` では消えません。`docker volume rm tomoshibi-data-restored tomoshibi-data` で消します。

## 関連する手引き

- [使い方](guide.md)
- [Ambient からの移行](migration.md)
- [運用ガイド（バックアップ・復元・アップデート・設定）](operations.md)
- [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md)
- [Raspberry Pi・Linux で Tomoshibi を動かす](quickstart-raspberrypi.md)
