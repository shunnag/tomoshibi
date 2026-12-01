<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Raspberry Pi・Linux で Tomoshibi を動かす

Raspberry Pi や、Debian・Ubuntu の Linux パソコンを、Tomoshibi 専用のサーバーにする手順です。
コマンドは、コピーして貼り付け、`Enter` キーで実行します。方法 B では、コマンドを 1 つずつに分けて、何が表示されればうまくいったのかを書いています。

動かし方は 2 通りあります。

- **方法 A: Docker で動かす（おすすめ）**。アップデートやバックアップの手順が、ほかのパソコンと同じです。
- **方法 B: プログラム単体で動かす**。Docker を使わないぶん、メモリの使用量が少なく済みます。まず手元で試してから、自動で動くようにインストールします。

## 必要なもの

- 動かす機械: 次のどちらか
  - Raspberry Pi 4 または 5（メモリ 2 GB 以上がおすすめ）
    - Raspberry Pi 3 などメモリ 1 GB の機種では、公開イメージ（方法 A）か方法 B を使います。イメージを自分で作ると、メモリが足りなくなることがあります。
  - Debian や Ubuntu が動くパソコン（小さなパソコンや、使わなくなったノートパソコンなど）
- OS: 次のどれか
  - Raspberry Pi OS（64-bit がおすすめ。32-bit でも動きます）。microSD カードに書き込むには Raspberry Pi Imager を使います。別のパソコンから操作するときは、Imager の設定で SSH を有効にしておきます。
  - Debian や Ubuntu
  - どれも **systemd**（Linux でプログラムを自動で起動・管理するしくみ）を使っています。方法 B のインストールには systemd が必要です。systemd のない環境（コンテナの中など）でも、方法 B の「[まず試してみる（systemd なし）](#2-まず試してみるsystemd-なし)」の方法なら動かせます。
- コマンド `sudo` と `curl`
  - `sudo` は、管理者の権限でコマンドを実行するためのコマンドです。`curl` は、ネットワークからファイルを取ってきたり、Tomoshibi に試しにデータを送ったりするのに使います。
  - Raspberry Pi OS には、ふつうははじめから入っています。Debian や Ubuntu では、入っていないことがあります（[次の節](#sudo-と-curl-を確かめる入れる)）。
- 有線 LAN（おすすめ）または Wi-Fi のネットワーク

別のパソコンから SSH でつなぐときは、次のように入力します（`<ユーザー名>` は Imager や OS のインストールで決めたユーザー名に置きかえます。`< >` は付けません）。

```sh
ssh -l <ユーザー名> raspberrypi.local
```

Raspberry Pi 以外のパソコンでは、`raspberrypi.local` の代わりに、そのパソコンの名前か IP アドレスを使います。

### sudo と curl を確かめる・入れる

次の 2 つのコマンドを実行します。

```sh
sudo --version
```

```sh
curl --version
```

`Sudo version 1.9.16p2`、`curl 8.14.1 ...` のように、バージョン番号で始まる行が表示されれば OK です（数字は OS によって違います）。

`command not found`（または「コマンドが見つかりません」）と表示されたときは、次のように入れます。

**`sudo` は使えて、`curl` だけがないとき**は、次の 2 つを実行します。エラーの表示がなく、次の入力を待つ状態に戻れば OK です。

```sh
sudo apt update
```

```sh
sudo apt install -y curl
```

**`sudo` もないとき**（Debian を最小構成で入れたときなど）は、次のようにします。

1. 管理者（root）に切りかえます。OS のインストールで決めた root のパスワードを聞かれるので、入力します（入力した文字は表示されません）。

   ```sh
   su -
   ```

   行の先頭の記号が `#` に変われば、管理者になっています。

2. `sudo` と `curl` を入れます。

   ```sh
   apt update
   ```

   ```sh
   apt install -y sudo curl
   ```

   エラーの表示がなく、次の入力を待つ状態に戻れば OK です。

3. 自分のユーザーが `sudo` を使えるようにします（`<ユーザー名>` は自分のユーザー名に置きかえます）。何も表示されなければ OK です。

   ```sh
   usermod -aG sudo <ユーザー名>
   ```

4. 管理者をやめて、いったんログアウトします。

   ```sh
   exit
   ```

   ```sh
   exit
   ```

5. もう一度ログインして（SSH の場合はつなぎ直して）、`sudo --version` と `curl --version` をもう一度確かめます。

`sudo` を付けたコマンドを実行すると、パスワードを聞かれることがあります。そのときは、自分のユーザーのパスワードを入力します（入力した文字は表示されません）。

## はじめに: IP アドレスを固定する

デバイスは決まった宛先にデータを送るので、Raspberry Pi（またはパソコン）の IP アドレスが変わると困ります。
ルーターの設定画面で、その機械にいつも同じ IP アドレスを割り当てる設定（「DHCP 固定割り当て」「IP アドレス予約」などと呼ばれます）をしておきましょう。

今の IP アドレスは、次のコマンドで分かります。

```sh
hostname -I
```

`192.168.1.10` のような数字が表示されます。いくつか表示されたときは、最初のものを使います。この手引きでは、IP アドレスを `192.168.1.10` として説明します。

## 方法 A: Docker で動かす（おすすめ）

### 1. Docker を入れる

Docker 社が用意しているインストール用のスクリプトを使います。

```sh
curl -fsSL https://get.docker.com -o get-docker.sh
sudo sh get-docker.sh
sudo usermod -aG docker $USER
```

3 行目は、今のユーザーが `sudo` なしで Docker を使えるようにする設定です。
設定を反映させるため、いったんログアウトしてログインし直します（SSH の場合はつなぎ直します）。

ログインし直したら、確かめます。どちらもバージョン番号が表示されれば OK です。

```sh
docker --version
docker compose version
```

### 2. Tomoshibi を手に入れる

```sh
sudo apt update
sudo apt install -y git
git clone https://github.com/shunnag/tomoshibi.git
cd tomoshibi/deploy/compose
```

公開イメージを使う設定にします。Raspberry Pi でイメージを作ると時間がかかる（数十分）ので、公開イメージを使うのがおすすめです。

```sh
cp .env.example .env
echo "TOMOSHIBI_IMAGE=ghcr.io/shunnag/tomoshibi:latest" >> .env
```

> **お知らせ:** Tomoshibi は最初のリリースの準備中です。公開イメージがまだないときは、上の 2 行を実行せずに次へ進みます。Raspberry Pi の中でイメージを作るので、1 回目の起動に数十分かかります。

### 3. 起動する

```sh
docker compose up -d
```

1 回目は、イメージのダウンロードに数分かかります。

### 4. 確かめる

```sh
docker compose ps
```

```sh
curl http://localhost/healthz
```

`STATUS` の欄が `Up ... (healthy)` になり、`ok` と表示されれば動いています。
起動した直後は `(health: starting)` と表示されます。30 秒ほど待ってから、もう一度確かめてください。

セットアップコード（最初の 1 回だけ使う合いことば）を表示します。

```sh
docker compose logs | grep setup_code
```

次のような行が表示されます。`setup_code=` のあとの文字（例の `ABCD-EFGH-JKMN-PQRS-TUVW` の部分。実際は毎回違います）がセットアップコードです。

```text
tomoshibi-1  | time=... level=WARN msg="first-run setup: ..." setup_code=ABCD-EFGH-JKMN-PQRS-TUVW url=http://localhost:8080/setup file=/data/setup-code.txt
```

ログの中の `url=` の 8080 は、コンテナの中の番号です。ブラウザーでは `http://192.168.1.10/`（Raspberry Pi の IP アドレス）を開きます。
[最初のログイン（管理者を作る）](#最初のログイン管理者を作る) に進んでください。

止め方、アップデート、バックアップの手順は [Docker で Tomoshibi を始める](quickstart-docker.md) と同じです。
コマンドは `tomoshibi/deploy/compose` フォルダーの中で実行します。

## 方法 B: プログラム単体で動かす

次の順に進めます。

1. 配布ファイルを手に入れる
2. まず試してみる（systemd なし）
3. インストールして、自動で動くようにする（systemd）
4. 確かめる

### 1. 配布ファイルを手に入れる

> **お知らせ:** Tomoshibi は最初のリリースの準備中です。[リリースのページ](https://github.com/shunnag/tomoshibi/releases) にまだファイルがないときは、方法 A（Docker）を使ってください。

機械の種類（CPU）によって、使うファイルが変わります。次のコマンドで確かめます。

```sh
uname -m
```

| 表示 | 機械 | 使うファイルの名前 |
|---|---|---|
| `aarch64` | Raspberry Pi（64-bit） | `linux_arm64` が入ったもの |
| `armv7l` | Raspberry Pi（32-bit） | `linux_armv7` が入ったもの |
| `x86_64` | ふつうのパソコン（Intel・AMD） | `linux_amd64` が入ったもの |

パソコンのブラウザーで [Tomoshibi のリリースのページ](https://github.com/shunnag/tomoshibi/releases) を開き、いちばん新しいリリースの「Assets」で、そのファイル（`tomoshibi_<バージョン>_linux_arm64.tar.gz` など）を右クリックして、リンクのアドレスをコピーします。
Raspberry Pi で、次のようにダウンロードします（`<コピーしたリンク>` を、コピーしたリンクに置きかえます。`< >` は付けません）。

```sh
curl -fLO <コピーしたリンク>
```

ダウンロードの進み具合が表示され、次の入力を待つ状態に戻れば終わりです。

ダウンロードしたファイルを展開します。`<バージョン>` は、ファイル名に入っている実際の番号に置きかえます（たとえば、ファイル名が `tomoshibi_1.0.0_linux_arm64.tar.gz` なら `1.0.0`）。`linux_arm64` の部分も、自分のファイルに合わせます。

```sh
tar xzf tomoshibi_<バージョン>_linux_arm64.tar.gz
```

何も表示されなければ、展開できています。できたフォルダーに入り、中身を確かめます。

```sh
cd tomoshibi_<バージョン>_linux_arm64
```

```sh
ls
```

`tomoshibi`（プログラム）と `tomoshibi.service`（systemd の設定ファイル）が表示されれば OK です。ほかに、ライセンスなどのファイルも入っています。

```text
LICENSE-APACHE  LICENSE-MIT  NOTICE  README.md  THIRD_PARTY_NOTICES  tomoshibi  tomoshibi.service
```

このあとの方法 B のコマンドは、すべてこのフォルダーの中で実行します。

### 2. まず試してみる（systemd なし）

インストールする前に、このフォルダーの中で、そのまま動かしてみます。systemd のない環境でも、この方法で動かせます。

```sh
./tomoshibi serve --data ./tomoshibi-data
```

- `--data ./tomoshibi-data` は、データを置くフォルダー（データディレクトリ）の指定です。今いるフォルダーの中に `tomoshibi-data` が自動で作られ、データベースなどが入ります。
- 起動すると、動作の記録（ログ）が表示され続けます。止めるまで、この画面には次のコマンドを入力できません。**この画面（ターミナル）を閉じると、Tomoshibi も止まります。**

ふつうのユーザーで動かすと、次のように表示されます（`...` は省略した部分です）。

```text
*** ポート :80 を使えません (listen tcp :80: bind: permission denied)。代わりに :8080 で待ち受けます。デバイスからの送信にはポート 80 が必要です。
*** Cannot listen on :80 (listen tcp :80: bind: permission denied); using :8080 instead. Devices need port 80.

time=... level=INFO msg="tomoshibi started" version=... listen=[::]:8080 data=.../tomoshibi-data web_ui=true
time=... level=WARN msg="first-run setup: open the setup page and enter the setup code (初回セットアップ: ...)" setup_code=ABCD-EFGH-JKMN-PQRS-TUVW url=http://localhost:8080/setup file=.../tomoshibi-data/setup-code.txt
time=... level=WARN msg="server.public_url is not set although other hosts can reach this server; ..." listen=[::]:8080
```

表示の意味:

| 表示 | 意味 |
|---|---|
| `*** ポート :80 を使えません` | Linux では、ふつうのユーザーは 80 番ポートを使えません（1024 より小さい番号のポートは、管理者の権限が必要です）。そのため、代わりに 8080 番ポートで動いています。試すだけなら、このままでかまいません。3 でインストールすると、80 番で動きます |
| `listen=` | 最後の数字が、待ち受けているポート（通信の受け口の番号）です。`[::]:8080` なら 8080 番、`[::]:80` なら 80 番です |
| `setup_code=` | セットアップコード（最初の 1 回だけ使う合いことば）です。例の `ABCD-EFGH-JKMN-PQRS-TUVW` の部分で、実際は毎回違います |
| `url=` | この機械のブラウザーで開くときのアドレスです。ほかのパソコンからは、`localhost` を IP アドレスに置きかえて開きます |
| `server.public_url is not set ...` | 画面の正式なアドレス（`server.public_url`）が決まっていない、という注意です。試すだけなら、このままで使えます（[画面の正式なアドレスを決める](#画面の正式なアドレスを決めるserverpublic_url)） |

80 番ポートが使えたとき（管理者の権限で動かしたときなど）は、`***` の 2 行は表示されず、`listen=[::]:80` と `url=http://localhost:80/setup` になります。

同じネットワークのパソコンのブラウザーで `http://192.168.1.10:8080/` を開きます（`192.168.1.10` は Raspberry Pi の IP アドレスに、`8080` は `listen=` の番号に合わせます。80 番のときは `:8080` を付けずに `http://192.168.1.10/`）。
「初期セットアップ」の画面が表示されたら、[最初のログイン（管理者を作る）](#最初のログイン管理者を作る) の手順で管理者を作ります。

止めるときは、Tomoshibi を動かしている画面で `Ctrl` + `C` を押します。次の 2 行が表示されたら止まっています。

```text
time=... level=INFO msg="shutting down"
time=... level=INFO msg="tomoshibi stopped"
```

もう一度動かすときは、同じフォルダーで同じコマンド（`./tomoshibi serve --data ./tomoshibi-data`）を実行します。データは `tomoshibi-data` に残っています。

- systemd のない環境で使い続けるときは、この方法で動かします。ただし、8080 番で動いている間は、デバイスからのデータは届きません（デバイスは 80 番ポートに送ってきます）。デバイスから受け取るときは、3 の方法でインストールするか、方法 A（Docker）を使います。
- ここで試しに作った管理者やチャネルは、3 でインストールした Tomoshibi には引き継がれません（データの置き場所が違うためです）。3 のあとで、管理者をもう一度作ります。試しに作ったデータがいらなければ、Tomoshibi を止めてから `rm -r tomoshibi-data` で消せます。

### 3. インストールして、自動で動くようにする（systemd）

2 で試した Tomoshibi は、`Ctrl` + `C` で止めておきます。
次のコマンドを、1 つずつ実行します。

1. プログラムを決まった場所にコピーします。何も表示されなければ OK です。

   ```sh
   sudo install -m 0755 tomoshibi /usr/local/bin/tomoshibi
   ```

   コピーできたか確かめます。`tomoshibi 1.0.0 (...)` のように、`tomoshibi` とバージョン番号が表示されれば OK です。

   ```sh
   tomoshibi version
   ```

2. Tomoshibi 専用のユーザーを作ります。安全のため、管理者の権限を持たないユーザーで動かします。何も表示されなければ OK です。

   ```sh
   sudo useradd --system --home-dir /var/lib/tomoshibi --no-create-home --shell /usr/sbin/nologin tomoshibi
   ```

   `useradd: user 'tomoshibi' already exists` と表示されたときは、もう作られています。そのまま次へ進みます。

3. systemd の設定ファイルをコピーします。何も表示されなければ OK です。

   ```sh
   sudo install -m 0644 tomoshibi.service /etc/systemd/system/tomoshibi.service
   ```

4. systemd に設定ファイルを読み込ませます。何も表示されなければ OK です。

   ```sh
   sudo systemctl daemon-reload
   ```

   `System has not been booted with systemd as init system (PID 1). Can't operate.` と表示されたときは、この環境には systemd がありません。2 の「まず試してみる」の方法で動かしてください。

5. Tomoshibi を起動し、電源を入れ直したときも自動で起動するようにします。

   ```sh
   sudo systemctl enable --now tomoshibi
   ```

   `Created symlink` で始まる 1 行が表示されれば OK です。

データは `/var/lib/tomoshibi`（データディレクトリ）に保存されます。このフォルダーは systemd が自動で作ります。

### 4. 確かめる

動いているか確かめます。

```sh
systemctl status tomoshibi
```

`Active: active (running)` と表示されれば動いています。表示は `q` を押すと終わります。

```sh
curl http://localhost/healthz
```

`ok` と表示されれば、80 番ポートで受け付けています。
`ok` 以外（エラーや、別のソフトのページの中身など）が表示されたときは、次のログで `listen=` を確かめます。`listen=[::]:8080` なら、8080 番で動いています（[ポートが使えないとき](#80-番ポートが使えないとき8080-番で動いているとき)）。

ログ（動作の記録）を見ます。

```sh
sudo journalctl -u tomoshibi -n 50
```

`tomoshibi started` の行の `listen=[::]:80` が、80 番ポートで動いているしるしです。`sudo` を付けないと、`-- No entries --` と表示されて、ログが見えないことがあります。

セットアップコードを表示します。`ABCD-EFGH-JKMN-PQRS-TUVW` のような文字が表示されます（実際は毎回違います）。

```sh
sudo cat /var/lib/tomoshibi/setup-code.txt
```

同じネットワークのパソコンのブラウザーで `http://192.168.1.10/`（Raspberry Pi の IP アドレス）を開き、[最初のログイン（管理者を作る）](#最初のログイン管理者を作る) の手順で管理者を作ります。

### 80 番ポートが使えないとき（8080 番で動いているとき）

80 番ポートをほかのソフト（Web サーバーなど）が使っていると、Tomoshibi は代わりに 8080 番ポートで動き、ログに次のように表示します。

```text
*** ポート :80 を使えません (listen tcp :80: bind: address already in use)。代わりに :8080 で待ち受けます。デバイスからの送信にはポート 80 が必要です。
```

`http://192.168.1.10/` と `http://192.168.1.10:8080/` は、同じ機械でも別の宛先です（`:8080` を書かないアドレスは 80 番ポートを指します）。
8080 番で動いている間も、画面は `http://192.168.1.10:8080/` で開けます。でも、デバイスは 80 番ポートに送ってくるので、データは届きません。

80 番ポートを使っているソフトは、次のコマンドで分かります。`users:((` のあとの名前が、そのソフトです。

```sh
sudo ss -ltnp 'sport = :80'
```

そのソフトを止めて、電源を入れ直しても動き出さないようにします（`<名前>` はソフトの名前、たとえば `apache2` や `nginx` に置きかえます）。

```sh
sudo systemctl disable --now <名前>
```

そのあと、Tomoshibi を起動し直します。`sudo journalctl -u tomoshibi -n 5` で、`listen=[::]:80` になったことを確かめます。

```sh
sudo systemctl restart tomoshibi
```

### 止める・動かす

```sh
sudo systemctl stop tomoshibi
sudo systemctl start tomoshibi
```

自動で起動しないようにするときは、次のコマンドを使います。

```sh
sudo systemctl disable tomoshibi
```

### アップデート

新しいバージョンの配布ファイルを展開したフォルダーで、次のコマンドを実行します。先に、管理画面でバックアップを取っておくと安心です。

```sh
sudo systemctl stop tomoshibi
sudo install -m 0755 tomoshibi /usr/local/bin/tomoshibi
sudo systemctl start tomoshibi
```

### バックアップと復元

- バックアップは、管理画面の「管理」→「バックアップ」で作り、「ダウンロード」でパソコンに保存します。
- 復元の手順は、[運用ガイドの「プログラム単体（systemd）の場合」](operations.md#プログラム単体systemdの場合) にあります。

## 最初のログイン（管理者を作る）

方法 A・方法 B のどちらでも、同じ手順です。

1. 同じネットワークのパソコンのブラウザーで、Tomoshibi の画面を開きます。
   - 80 番ポートで動いているとき: `http://192.168.1.10/`（Raspberry Pi の IP アドレス）
   - 8080 番ポートで動いているとき: `http://192.168.1.10:8080/`
   - Raspberry Pi 自身のブラウザーで開くときは、`192.168.1.10` の代わりに `localhost` を使えます。

   「初期セットアップ」の画面が表示されます。IP アドレスで開いてください。`raspberrypi.local` のような名前で開くとセットアップできません（[画面の正式なアドレスを決める](#画面の正式なアドレスを決めるserverpublic_url)）。
2. 「セットアップコード」に、セットアップコードを入力します。
3. 管理者の「メールアドレス」を入力します。このメールアドレスでログインします。
4. 「表示名（任意）」は、画面の右上などに表示される名前です。空欄でもかまいません。
5. 「パスワード」と「パスワード（確認）」に、同じパスワードを入力します。8 文字以上で、メールアドレスと同じものは使えません。
6. 「タイムゾーン」は、日本で使うなら `Asia/Tokyo` のままにします。
7. 「地図の背景」は、はじめは「OpenStreetMap を使う」が選ばれています。インターネットにつながらない場所で使うときは、「使わない（インターネットにつながない環境向け）」を選びます。
8. 「管理者アカウントを作成」を押します。

作成すると、そのままログインした状態になり、「マイチャネル」の画面が表示されます。セットアップコードは、この 1 回で使えなくなります。

![初期セットアップの画面](../images/01-setup.png)

うまくいかないとき:

| 表示 | どうするか |
|---|---|
| 「セットアップコードが正しくありません。」 | ログか `setup-code.txt` のコードを、もう一度確かめて入力します（大文字と小文字、`-` の有無は区別しません） |
| 「このアドレスではセットアップできません。」 | 名前ではなく、IP アドレスで開き直します（[画面の正式なアドレスを決める](#画面の正式なアドレスを決めるserverpublic_url)） |
| 「セットアップはすでに完了しています。」 | 管理者はもう作られています。ログイン画面からログインします |

次は、[使い方](guide.md) を見ながらチャネルを作るか、[Ambient からの移行](migration.md) で今までのチャネルを取り込みます。

## 画面の正式なアドレスを決める（server.public_url）

Tomoshibi は、ほかのサイトからの悪用を防ぐため、画面を開いたアドレスを確かめています。
画面の正式なアドレス（`server.public_url`）を決めていない間は、次のようになります。

- ログに `server.public_url is not set although other hosts can reach this server ...`（ほかの機械からつながるのに、正式なアドレスが決まっていない）と表示されます。「管理」→「システム」にも、同じ注意が表示されます。
- 最初のセットアップ（管理者を作る）は、IP アドレス（`http://192.168.1.10/` など）か `localhost` で開いたときだけできます。`http://raspberrypi.local/` のような名前で開くと、「このアドレスではセットアップできません。」と表示されます。

決めていなくても、画面を IP アドレスで開けば使えます。ただし、ほかの機械からつながるサーバーでは、決めておくことをおすすめします。決めると、ログと「管理」→「システム」の注意も出なくなります。

- いつも IP アドレスで開くなら、`http://192.168.1.10` のように、その IP アドレスを決めます。
- `http://raspberrypi.local/` のような名前で開きたいときは、その名前を決めます。決めると、その名前で開いてもセットアップできます。

方法 B（systemd）では、次のようにします。

1. 設定を開きます。

   ```sh
   sudo systemctl edit tomoshibi
   ```

2. エディターが開きます。`### Anything between here and the comment below will become the contents of the drop-in file` の行と、`### Edits below this comment will be discarded` の行の間に、次の 2 行を書きます（2 行目の `http://raspberrypi.local` は、ブラウザーで開くアドレスにします。IP アドレスなら `http://192.168.1.10` のように書きます）。ほかの場所に書くと、保存されません。

   ```text
   [Service]
   Environment=TOMOSHIBI_SERVER_PUBLIC_URL=http://raspberrypi.local
   ```

3. 保存して閉じます（`nano` の場合は `Ctrl` + `O`、`Enter` で保存し、`Ctrl` + `X` で閉じます）。`Successfully installed edited file` と表示されれば OK です。
4. 起動し直します。

   ```sh
   sudo systemctl restart tomoshibi
   ```

起動し直したあとのログ（`sudo journalctl -u tomoshibi -n 5`）に、`server.public_url is not set` の行が出なくなります。

- 8080 番など、80 番以外のポートで動いているときは、ポート番号まで書きます（例: `http://raspberrypi.local:8080`）。
- 決めたあとは、画面をいつもそのアドレスで開きます。ほかのアドレス（IP アドレスや `localhost`）で開くと、ログインや保存のときに「この操作は許可されていません。」と表示されて、先に進めません。
- 方法 B の「まず試してみる」の方法で動かしているときは、データディレクトリ（`tomoshibi-data`）に `tomoshibi.toml` というファイルを作り、次の 2 行を書きます。Tomoshibi を起動し直すと、ログに `configuration file read` と表示されて、設定が使われます。

  ```toml
  [server]
  public_url = "http://raspberrypi.local:8080"
  ```

- 方法 A（Docker）のときは、[運用ガイドの「Docker で環境変数を使う」](operations.md#docker-で環境変数を使う) の方法で、`TOMOSHIBI_SERVER_PUBLIC_URL` を決めます。
- そのパソコンから `raspberrypi.local` という名前で開けないときは、IP アドレスで開いてください。
- 設定のしかたのくわしい説明は [運用ガイド](operations.md#4-設定を変える環境変数設定ファイル) にあります。

## microSD カードについてのアドバイス

microSD カードは、書き込みをくり返すと少しずつ傷みます。長く使うときは、次のようにするのがおすすめです。

- USB 接続の SSD から Raspberry Pi を起動する。
- バックアップを、パソコンや NAS、USB ディスクなど、別の機器にコピーしておく。Tomoshibi は毎日、自動でバックアップを作りますが（[運用ガイド](operations.md#自動バックアップ)）、置き場所は同じ microSD カードなので、カードが壊れるといっしょに失われます。

> **上級者向け:** 方法 A で、ボリュームの代わりに USB ディスク上のフォルダーをデータ置き場にする（`compose.yaml` の `tomoshibi-data:/data` をフォルダーのパスに変える）場合は、そのフォルダーの持ち主を Tomoshibi のコンテナのユーザー（番号 65532）にしておく必要があります。
> 例: `sudo chown 65532:65532 /mnt/ssd/tomoshibi`

## 関連する手引き

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [使い方](guide.md)
- [Ambient からの移行](migration.md)
- [運用ガイド](operations.md)
- [困ったとき（FAQ）](faq.md)
