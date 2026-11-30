<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Raspberry Pi で Tomoshibi を動かす

> **下書き（プレビュー版向け）です。** 「（準備中）」と書いた手順は、まだできあがっていない機能に関わるもので、今は使えません。

Raspberry Pi を Tomoshibi 専用のサーバーにする手順です。
コマンドは、そのままコピーして貼り付けて使えます。

動かし方は 2 通りあります。

- **方法 A: Docker で動かす（おすすめ）**。アップデートやバックアップの手順が、ほかのパソコンと同じです。
- **方法 B: プログラム単体で動かす（準備中）**。Docker を使わないぶん、メモリの使用量が少なく済みます。

## 用意するもの

- Raspberry Pi 4 または 5（メモリ 2 GB 以上がおすすめ）
  - Raspberry Pi 3 などメモリ 1 GB の機種では、方法 A のイメージ作成でメモリが足りなくなることがあります。
- Raspberry Pi OS（64-bit）を書き込んだ microSD カード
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

（準備中）リポジトリはまだ公開前です。公開後は、次のコマンドで手に入ります。

```sh
sudo apt update
sudo apt install -y git
git clone https://github.com/shunnag/tomoshibi.git
cd tomoshibi/deploy/compose
```

### 3. 起動する

```sh
docker compose up -d --build
```

Raspberry Pi では、1 回目のイメージ作成にかなり時間がかかります（数十分かかることもあります）。

（準備中）公開イメージが用意されると、イメージを作らずにダウンロードするだけで始められるようになります。

### 4. 確かめる・画面を開く

```sh
docker compose ps
curl http://localhost/healthz
```

`STATUS` の欄が `Up ... (healthy)` になり、`ok` と表示されれば動いています。
同じネットワークのパソコンのブラウザーで `http://<Raspberry Pi の IP アドレス>/` を開くと、画面が表示されます。

止め方、アップデート、バックアップの手順は [Docker で Tomoshibi を始める](quickstart-docker.md) と同じです。
コマンドは `tomoshibi/deploy/compose` フォルダーの中で実行します。

## 方法 B: プログラム単体で動かす（準備中）

（準備中）配布ファイル（アーカイブ）は最初のリリースで公開する予定です。それまでは、この方法は使えません。

### 1. 配布ファイルを手に入れる（準備中）

OS が 64-bit か 32-bit かで、使うファイルが変わります。次のコマンドで確かめます。

```sh
uname -m
```

- `aarch64` と表示されたら 64-bit です。名前に `linux_arm64` が入ったファイルを使います。
- `armv7l` と表示されたら 32-bit です。名前に `linux_armv7` が入ったファイルを使います。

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

### 3. 確かめる

```sh
systemctl status tomoshibi
curl http://localhost/healthz
```

`active (running)` と表示され、`ok` が返ってくれば動いています。
同じネットワークのパソコンのブラウザーで `http://<Raspberry Pi の IP アドレス>/` を開きます。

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

### アップデート（準備中）

新しいバージョンの配布ファイルを展開したフォルダーで、次のコマンドを実行します。

```sh
sudo systemctl stop tomoshibi
sudo install -m 0755 tomoshibi /usr/local/bin/tomoshibi
sudo systemctl start tomoshibi
```

### バックアップと復元

バックアップ（ホームフォルダーに `tomoshibi-backup.tar.gz` を作ります）:

```sh
sudo systemctl stop tomoshibi
sudo tar czf ~/tomoshibi-backup.tar.gz -C /var/lib/tomoshibi .
sudo systemctl start tomoshibi
```

復元（今のデータは、バックアップの中身で上書きされます）:

```sh
sudo systemctl stop tomoshibi
sudo tar xzf ~/tomoshibi-backup.tar.gz -C /var/lib/tomoshibi
sudo systemctl start tomoshibi
```

## microSD カードについてのアドバイス

microSD カードは、書き込みをくり返すと少しずつ傷みます。長く使うときは、次のようにするのがおすすめです。

- USB 接続の SSD から Raspberry Pi を起動する。
- 定期的にバックアップを取り、パソコンや NAS、USB ディスクなど、別の機器にコピーしておく。

（準備中）Tomoshibi 自身による自動バックアップは、これからのバージョンで追加します。

> **上級者向け:** 方法 A で、ボリュームの代わりに USB ディスク上のフォルダーをデータ置き場にする（`compose.yaml` の `tomoshibi-data:/data` をフォルダーのパスに変える）場合は、そのフォルダーの持ち主を Tomoshibi のコンテナのユーザー（番号 65532）にしておく必要があります。
> 例: `sudo chown 65532:65532 /mnt/ssd/tomoshibi`

## 関連する手引き

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [Ambient からの移行](migration.md)
