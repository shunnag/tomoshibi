<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Raspberry Pi で Tomoshibi を動かす

Raspberry Pi を Tomoshibi 専用のサーバーにする手順です。
コマンドは、そのままコピーして貼り付けて使えます。

動かし方は 2 通りあります。

- **方法 A: Docker で動かす（おすすめ）**。アップデートやバックアップの手順が、ほかのパソコンと同じです。
- **方法 B: プログラム単体で動かす**。Docker を使わないぶん、メモリの使用量が少なく済みます。

## 用意するもの

- Raspberry Pi 4 または 5（メモリ 2 GB 以上がおすすめ）
  - Raspberry Pi 3 などメモリ 1 GB の機種でも、公開イメージ（方法 A）か方法 B なら動きます。イメージを自分で作るとメモリが足りなくなることがあります。
- Raspberry Pi OS（64-bit がおすすめ。32-bit でも動きます）を書き込んだ microSD カード
  - 書き込みには Raspberry Pi Imager を使います。別のパソコンから操作するときは、Imager の設定で SSH を有効にしておきます。
- 有線 LAN（おすすめ）または Wi-Fi のネットワーク

別のパソコンから SSH でつなぐときは、次のように入力します（`<ユーザー名>` は Imager で決めたユーザー名に置きかえます）。

```sh
ssh -l <ユーザー名> raspberrypi.local
```

## はじめに: IP アドレスを固定する

デバイスは決まった宛先にデータを送るので、Raspberry Pi の IP アドレスが変わると困ります。
ルーターの設定画面で、Raspberry Pi にいつも同じ IP アドレスを割り当てる設定（「DHCP 固定割り当て」「IP アドレス予約」などと呼ばれます）をしておきましょう。

Raspberry Pi の今の IP アドレスは、次のコマンドで分かります（最初に表示される数字）。

```sh
hostname -I
```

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

### 3. 起動する

```sh
docker compose up -d
```

1 回目は、イメージのダウンロードに数分かかります。

### 4. 確かめる・最初のログイン

```sh
docker compose ps
curl http://localhost/healthz
```

`STATUS` の欄が `Up ... (healthy)` になり、`ok` と表示されれば動いています。

セットアップコードを表示します。

```sh
docker compose logs | grep setup_code
```

同じネットワークのパソコンのブラウザーで `http://<Raspberry Pi の IP アドレス>/` を開き、「初期セットアップ」の画面でセットアップコードを入力して、管理者のメールアドレスとパスワードを決めます。
画面の入力のしかたは、[Docker の手引きの「最初のログイン」](quickstart-docker.md#4-最初のログイン管理者を作る) と同じです。

止め方、アップデート、バックアップの手順は [Docker で Tomoshibi を始める](quickstart-docker.md) と同じです。
コマンドは `tomoshibi/deploy/compose` フォルダーの中で実行します。

## 方法 B: プログラム単体で動かす

### 1. 配布ファイルを手に入れる

OS が 64-bit か 32-bit かで、使うファイルが変わります。次のコマンドで確かめます。

```sh
uname -m
```

- `aarch64` と表示されたら 64-bit です。名前に `linux_arm64` が入ったファイルを使います。
- `armv7l` と表示されたら 32-bit です。名前に `linux_armv7` が入ったファイルを使います。

[Tomoshibi のリリースのページ](https://github.com/shunnag/tomoshibi/releases) で、いちばん新しいリリースの「Assets」から、そのファイル（`tomoshibi_<バージョン>_linux_arm64.tar.gz` など）のリンクをコピーし、Raspberry Pi でダウンロードします。

```sh
curl -fLO <コピーしたリンク>
```

ダウンロードしたファイルを展開し、できたフォルダーに入ります（`<バージョン>` は実際の番号に置きかえます）。

```sh
tar xzf tomoshibi_<バージョン>_linux_arm64.tar.gz
cd tomoshibi_<バージョン>_linux_arm64
```

### 2. インストールする

```sh
sudo install -m 0755 tomoshibi /usr/local/bin/tomoshibi
sudo useradd --system --home-dir /var/lib/tomoshibi --no-create-home --shell /usr/sbin/nologin tomoshibi
sudo install -m 0644 tomoshibi.service /etc/systemd/system/tomoshibi.service
sudo systemctl daemon-reload
sudo systemctl enable --now tomoshibi
```

- 2 行目で、Tomoshibi 専用のユーザーを作ります。安全のため、管理者の権限を持たないユーザーで動かします。
- 最後の行で、今すぐ起動し、電源を入れ直したときも自動で起動するようにします。
- データは `/var/lib/tomoshibi` に保存されます。

### 3. 確かめる・最初のログイン

```sh
systemctl status tomoshibi
curl http://localhost/healthz
```

`active (running)` と表示され、`ok` が返ってくれば動いています（`systemctl status` の表示は `q` で終わります）。

セットアップコードを表示します。

```sh
sudo cat /var/lib/tomoshibi/setup-code.txt
```

同じネットワークのパソコンのブラウザーで `http://<Raspberry Pi の IP アドレス>/` を開き、「初期セットアップ」の画面でセットアップコードを入力して、管理者のメールアドレスとパスワードを決めます（入力のしかたは [Docker の手引き](quickstart-docker.md#4-最初のログイン管理者を作る) と同じです）。

ログ（動作の記録）は次のコマンドで見られます。

```sh
journalctl -u tomoshibi -n 50
```

80 番ポートをほかのソフト（Web サーバーなど）が使っていると、Tomoshibi は代わりに 8080 番ポートで動き、ログにそのことを表示します。
デバイスからの受信には 80 番ポートが必要なので、そのソフトを止めてから `sudo systemctl restart tomoshibi` を実行してください。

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

## microSD カードについてのアドバイス

microSD カードは、書き込みをくり返すと少しずつ傷みます。長く使うときは、次のようにするのがおすすめです。

- USB 接続の SSD から Raspberry Pi を起動する。
- 定期的にバックアップを取り、パソコンや NAS、USB ディスクなど、別の機器にコピーしておく（今の版では、バックアップは自動では作られません）。

> **上級者向け:** 方法 A で、ボリュームの代わりに USB ディスク上のフォルダーをデータ置き場にする（`compose.yaml` の `tomoshibi-data:/data` をフォルダーのパスに変える）場合は、そのフォルダーの持ち主を Tomoshibi のコンテナのユーザー（番号 65532）にしておく必要があります。
> 例: `sudo chown 65532:65532 /mnt/ssd/tomoshibi`

## 関連する手引き

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [使い方](guide.md)
- [Ambient からの移行](migration.md)
- [運用ガイド](operations.md)
