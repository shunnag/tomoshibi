<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# VPS/クラウドで動かす（独自ドメイン＋HTTPS）

インターネット上のサーバー（VPS やクラウドの仮想マシン）で Tomoshibi を動かし、自分のドメイン名（例: `tomoshibi.example.com`）と HTTPS で使えるようにする手順です。
コマンドは、そのままコピーして貼り付けて使えます。

できあがると、次のように使えます。

- ブラウザー: `https://tomoshibi.example.com/` で画面を開きます（鍵マークの付いた HTTPS）。
- デバイス: 今までどおり `tomoshibi.example.com` の 80 番ポートに、普通の HTTP でデータを送ります。
- HTTPS の証明書は Let's Encrypt から自動で取得し、期限が近づくと自動で更新します。

この手引きでは、ドメイン名を `tomoshibi.example.com`、サーバーの IP アドレスを `203.0.113.10` として説明します。自分のものに読みかえてください。

## 全体の流れ

1. 小さなサーバー（VM）を用意する
2. ドメインの DNS に A レコードを追加する
3. ファイアウォールで 80 番と 443 番を開ける
4. サーバーに Docker を入れる
5. Tomoshibi を手に入れて、ドメイン名を設定する
6. HTTPS 付きで起動する
7. 最初のログイン（管理者を作る）
8. デバイスの送信先を変える
9. バックアップを取る

## 1. サーバー（VM）を用意する

Tomoshibi は小さなサーバーで動きます。目安は次のとおりです。

| 項目 | 目安 |
|---|---|
| CPU | 1 vCPU |
| メモリ | 1 GB（公開イメージを使う場合。イメージを自分で作るときはスワップを足します。4 節） |
| ディスク | 20 GB 以上 |
| OS | Ubuntu 24.04 LTS または Debian 12 / 13（64 ビット） |
| ネットワーク | 固定のグローバル IPv4 アドレスが 1 つ |

たとえば、次のようなサービスで「1 vCPU・メモリ 1 GB の Linux サーバー」を借ります。

- 大手クラウド: Amazon Lightsail、Amazon EC2、Google Cloud（Compute Engine）、Microsoft Azure（Virtual Machines）、Oracle Cloud
- 国内の VPS: さくらの VPS、ConoHa VPS、XServer VPS、KAGOYA CLOUD VPS

ポイント:

- **IP アドレスを固定にします。** クラウドによっては、サーバーを止めて動かし直すと IP アドレスが変わります。「静的 IP」「Elastic IP」「固定 IP アドレス」などの名前で、変わらないアドレスを割り当ててください。
- OS は Ubuntu か Debian を選ぶと、このあとのコマンドがそのまま使えます。
- サーバーを作ると、SSH でログインするためのユーザー名と鍵（またはパスワード）が案内されます。

自分のパソコンから SSH でサーバーに入ります（`ubuntu` の部分は、サービスが案内するユーザー名に変えます）。

```sh
ssh ubuntu@203.0.113.10
```

このあとのコマンドは、特に断りがなければ、このサーバーの中で実行します。

## 2. ドメインの DNS に A レコードを追加する

ドメイン名でサーバーにたどり着けるように、ドメインを管理しているサービス（お名前.com、ムームードメイン、Cloudflare、Amazon Route 53 など）の DNS 設定に、次のレコードを追加します。

| 種類（タイプ） | 名前（ホスト名） | 値（内容） |
|---|---|---|
| A | `tomoshibi` | `203.0.113.10`（サーバーの IP アドレス） |

- 名前を `tomoshibi` にすると、`tomoshibi.example.com` になります。ドメインそのもの（`example.com`）を使うときは、名前を空欄や `@` にします。
- **Cloudflare を使っている場合は「プロキシ」をオフ（DNS のみ、灰色の雲）にしてください。** プロキシを通すと、デバイスからの HTTP の送信が書きかえられたり、HTTPS に転送されたりして、デバイスが送れなくなることがあります。
- AAAA レコード（IPv6）は、サーバーに IPv6 アドレスがあり、ファイアウォールで IPv6 も開けたときだけ追加します。わからなければ追加しません。

反映されたかを、自分のパソコンで確かめます。サーバーの IP アドレスが表示されれば OK です。反映には数分から数時間かかることがあります。

```sh
nslookup tomoshibi.example.com
```

## 3. ファイアウォールで 80 番と 443 番を開ける

次の 3 つのポートへの接続を許可します。

| ポート | 使いみち |
|---|---|
| 22 | SSH（サーバーの操作）。できれば自分の IP アドレスからだけ許可します |
| 80 | デバイスからのデータ送信、Let's Encrypt の確認、ブラウザーを HTTPS へ案内 |
| 443 | ブラウザーや、HTTPS に対応したデバイスとの暗号化した通信、Let's Encrypt の確認 |

**80 番は閉じないでください。** 理由は 2 つあります。

- **デバイスは 80 番に、暗号化しない HTTP で送ってきます。** Ambient 用のライブラリを使うデバイスの多くは HTTPS を使えません。Tomoshibi はデバイスの送信先（`/api/v2`）を HTTPS に転送しないので、80 番を閉じるとデバイスのデータが届かなくなります。
- **Let's Encrypt は 443 番か 80 番で、ドメインの持ち主かどうかを確かめます。** 証明書を取るときと、約 60 日ごとの更新のたびに使います。443 番で確かめられなかったときは 80 番を使うので、両方を開けておくと確実です。

ブラウザーで `http://tomoshibi.example.com/` を開いた場合は、自動で `https://` のページに切りかわります。

### クラウド側の設定

多くのサービスでは、サーバーの外側にもファイアウォールがあります。管理画面で、80 番と 443 番（TCP）を「すべての送信元（0.0.0.0/0）」から許可してください。

| サービス | 設定の場所の例 |
|---|---|
| Amazon Lightsail | インスタンスの「ネットワーキング」タブ（IPv4 ファイアウォール） |
| Amazon EC2 | セキュリティグループのインバウンドルール |
| Google Cloud | VPC ネットワークの「ファイアウォール」（または VM の「HTTP / HTTPS トラフィックを許可する」） |
| Microsoft Azure | ネットワーク セキュリティ グループの受信セキュリティ規則 |
| さくらの VPS | パケットフィルター |
| ConoHa VPS | セキュリティグループ |

### サーバーの中の設定（Ubuntu の ufw を使う場合）

```sh
sudo ufw allow OpenSSH
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw enable
sudo ufw status
```

`ufw enable` で確認を求められたら `y` を入力します。SSH を許可してから有効にするので、接続は切れません。

## 4. Docker を入れる

Docker の公式のインストール用スクリプトを使います。

```sh
sudo apt-get update
sudo apt-get install -y git curl
curl -fsSL https://get.docker.com -o get-docker.sh
sudo sh get-docker.sh
sudo usermod -aG docker $USER
```

最後のコマンドは、`sudo` なしで `docker` を使えるようにするためのものです。いったん `exit` でログアウトし、もう一度 `ssh` でログインしてから、次のコマンドで確かめます。どちらもバージョン番号が表示されれば OK です。

```sh
docker --version
docker compose version
```

### イメージを自分で作るときは、スワップを足す

5 節の公開イメージを使う場合は、この手順は要りません。

Tomoshibi のイメージを自分で作るときは、一時的に 1 GB より多くのメモリを使います。メモリが 2 GB 未満のサーバーでは、次のコマンドで 2 GB のスワップ（メモリが足りないときに使うディスク上の領域）を足しておきます。

```sh
sudo fallocate -l 2G /swapfile
sudo chmod 600 /swapfile
sudo mkswap /swapfile
sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
free -h
```

`free -h` の `Swap:` の行が `2.0Gi` になっていれば OK です。

## 5. Tomoshibi を手に入れて、ドメイン名を設定する

```sh
git clone https://github.com/shunnag/tomoshibi.git
cd tomoshibi/deploy/compose
```

このあとのコマンドは、すべてこの `deploy/compose` フォルダーの中で実行します。

設定ファイル `.env` を作ります。

```sh
cp .env.example .env
nano .env
```

ファイルの最後に、次の 4 行を書き足します（`tomoshibi.example.com` と `you@example.com` は自分のものに変えます）。

```text
TOMOSHIBI_IMAGE=ghcr.io/shunnag/tomoshibi:latest
TOMOSHIBI_DOMAIN=tomoshibi.example.com
TOMOSHIBI_EMAIL=you@example.com
COMPOSE_FILE=compose.yaml:compose.https.yaml
```

- `TOMOSHIBI_IMAGE`: 公開されている Tomoshibi のイメージを使う、という指定です。この行を書かないと、サーバーの中でイメージを作ります（10 分くらいかかり、メモリが 1 GB のサーバーでは 4 節のスワップが必要です）。Tomoshibi は最初のリリースの準備中です。公開イメージがまだないときは、この行を書かずに進みます。

- `TOMOSHIBI_DOMAIN`: HTTPS の証明書を取るドメイン名です。2 節で A レコードを作った名前を書きます。
- `TOMOSHIBI_EMAIL`: Let's Encrypt に登録する連絡先のメールアドレスです。書かなくても動きます。
- `COMPOSE_FILE`: HTTPS の追加設定（`compose.https.yaml`）をいつも使う、という指定です。これで、このあとの `docker compose` のコマンドに `-f` を付けなくてよくなります。

`nano` では、`Ctrl` + `O`、`Enter` で保存し、`Ctrl` + `X` で終わります。

## 6. HTTPS 付きで起動する

```sh
docker compose up -d
```

- 1 回目は Tomoshibi のイメージをダウンロードします（`TOMOSHIBI_IMAGE` を書かなかったときは、イメージを作るので 10 分くらいかかります）。
- 起動すると、Tomoshibi が Let's Encrypt に証明書を申し込みます。ふつうは 1 分以内に終わります。

状態を確かめます。`STATUS` の欄が `Up ... (healthy)` になっていれば正常です。

```sh
docker compose ps
```

証明書が取れたかを、ログで確かめます。

```sh
docker compose logs | grep -i acme
```

`ACME certificate ready` と表示されていれば、証明書が取れています。
`ACME certificate not obtained yet` と表示されたときは、そのあとに理由が書かれています。「うまくいかないとき」を見てください。

自分のパソコンのブラウザーで `https://tomoshibi.example.com/healthz` を開き、`ok` と表示されれば完了です。

## 7. 最初のログイン（管理者を作る）

最初に起動したとき、Tomoshibi は 1 回だけ使える「セットアップコード」をログに書き出します。次のコマンドで表示します。

```sh
docker compose logs | grep setup_code
```

`setup_code=` のあとの文字列（`ABCD-EFGH-JKMN-PQRS-TUVW` のような形）がセットアップコードです。

1. ブラウザーで `https://tomoshibi.example.com/` を開きます。「初期セットアップ」の画面が表示されます。
2. 「セットアップコード」に、さきほどのコードを入力します。
3. 管理者の「メールアドレス」を入力します。このメールアドレスでログインします。
4. 「表示名（任意）」は、画面の右上や公開ボードに表示される名前です。空欄でもかまいません。
5. 「パスワード」と「パスワード（確認）」に、同じパスワードを入力します。8 文字以上で、メールアドレスと同じものは使えません。インターネットに公開するサーバーなので、長く、ほかで使っていないパスワードにします。
6. 「タイムゾーン」は、日本で使うなら `Asia/Tokyo` のままにします。
7. 「地図の背景」は、はじめから選ばれている「OpenStreetMap を使う」のままにします。
8. 「管理者アカウントを作成」を押します。

管理者ができると、そのままログインした状態になり、「マイチャネル」の画面が表示されます。セットアップコードは使えなくなります。

`TOMOSHIBI_DOMAIN` を書いたので、画面の正式なアドレス（`server.public_url`）は自動で `https://tomoshibi.example.com` になっています。画面は、いつもこのアドレスで開いてください。

> **大事:** インターネットに公開したサーバーでは、起動したらすぐにこの手順で管理者を作ってください。セットアップコードを知らない人は管理者を作れませんが、早めに済ませておくと安心です。

## 8. デバイスの送信先を変える

デバイスは、今までどおり **80 番ポートに HTTP で**送信します。送信先のホスト名を `tomoshibi.example.com` に変えるだけです。
変え方は [Ambient からの移行](migration.md#4-デバイスの送信先を-tomoshibi-に向ける) で説明しています。

- HTTPS で送れるデバイスやプログラムは、`https://tomoshibi.example.com/api/v2/...` にも送れます。中身は HTTP のときとまったく同じです。
- ブラウザーから `http://` でデータを送る仕組み（JavaScript のライブラリなど）を使っているときは、HSTS（`--tls-hsts`）をオンにしないでください。オンにすると、ブラウザーが `http://` での送信を止めてしまいます（既定はオフです）。

## 9. バックアップを取る

Tomoshibi のデータは、Docker の「ボリューム」`tomoshibi-data` に保存されています。

1. 管理者でログインし、「管理」→「バックアップ」を開きます。
2. 「今すぐバックアップ」を押し、一覧の「ダウンロード」で自分のパソコンに保存します。

サーバーが壊れたときのために、**バックアップは自分のパソコンなど、サーバーとは別の場所に保存してください。**
Tomoshibi は毎日、自動でもバックアップを作りますが（[運用ガイド](operations.md#自動バックアップ)）、置き場所はサーバーと同じディスクです。週に 1 回など、決めてダウンロードするようにします。

- バックアップには、パスワードの元になる情報やキーが入っています。人に渡したり、誰でも見られる場所に置いたりしないでください。
- HTTPS の証明書はバックアップに入っていません。復元したあとに、Tomoshibi が自動で取り直します。
- クラウドの「スナップショット」機能で、サーバーのディスクごと保存しておくのもおすすめです。

### 復元

復元のしかたは、[運用ガイドの「Docker の場合」](operations.md#docker-の場合) の手順と同じです（`.env` に `COMPOSE_FILE` を書いてあれば、コマンドはそのまま使えます）。
バックアップのファイルは、自分のパソコンから `scp` でサーバーに送ります（自分のパソコンで実行します）。

```sh
scp tomoshibi-backup.tar.gz ubuntu@203.0.113.10:tomoshibi/deploy/compose/
```

## 新しいバージョンにする（アップデート）

先にバックアップを取っておくと安心です。

```sh
cd ~/tomoshibi/deploy/compose
git pull
docker compose pull
docker compose up -d
```

`TOMOSHIBI_IMAGE` を書いていない（イメージを自分で作っている）場合は、最後の 2 行の代わりに `docker compose up -d --build` を実行します。
証明書はボリュームに保存されているので、アップデートしても取り直しにはなりません。

## うまくいかないとき

- **`ACME certificate not obtained yet` と表示される**: 次を確かめてから、`docker compose restart` で再起動します。
  - `nslookup tomoshibi.example.com` で、サーバーの IP アドレスが表示されるか（DNS が反映されるまで待つ）。
  - クラウド側とサーバーの中のファイアウォールで、80 番と 443 番が開いているか。
  - Cloudflare のプロキシがオフ（DNS のみ）になっているか。
  - `.env` の `TOMOSHIBI_DOMAIN` が、A レコードの名前と同じか。

  失敗を何度もくり返すと、Let's Encrypt の回数制限にかかり、しばらく証明書を取れなくなります。原因を直してから再起動してください。
- **`tls mode acme needs at least one domain` と表示されて止まる**: `.env` に `TOMOSHIBI_DOMAIN` が書かれていません。5 節を見直してください。
- **イメージを作っている途中で止まる、`Killed` と表示される**: メモリが足りません。5 節の `TOMOSHIBI_IMAGE` で公開イメージを使うか、4 節のスワップを足してから、もう一度 `docker compose up -d --build` を実行します。
- **`docker compose ps` で `unhealthy` と表示される**: `docker compose logs --tail 50` でエラーの内容を確かめてください。
- **デバイスからデータが届かない**: デバイスの送信先が `tomoshibi.example.com` の 80 番になっているか、80 番が開いているかを確かめます。[困ったとき](faq.md#デバイスからデータが届かない) も見てください。

## 関連する手引き

- [Docker で Tomoshibi を始める](quickstart-docker.md)（自分のパソコンや LAN の中で動かす）
- [Ambient からの移行](migration.md)
- [運用ガイド（バックアップ・復元・アップデート・設定）](operations.md)
- [困ったとき（FAQ）](faq.md)
- 設定の一覧（英語）: [docs/dev/settings.md](../dev/settings.md#https-tls)
