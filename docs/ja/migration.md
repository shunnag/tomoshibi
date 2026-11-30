<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Ambient からの移行

今まで Ambient にデータを送っていたデバイスやプログラムを、自分で動かす Tomoshibi に送るようにする手順です。
今までのチャネル番号とキー（ライトキー、リードキーなど）を Tomoshibi に取り込めば、多くのデバイスはプログラムを書きかえずに、そのまま使い続けられます。

> Tomoshibi は Ambient の運営会社とは関係のない、非公式のプロジェクトです。

コマンドは、そのままコピーして貼り付けて使えます。
例に出てくるチャネル番号 `70001`、キー、メールアドレス `taro@example.com`、IP アドレス `192.168.1.10` は説明用の値です。自分の値に置きかえてください。

手順の流れ:

1. [Tomoshibi を起動して管理者を作る](#1-tomoshibi-を起動して管理者を作る)
2. [今までのチャネルの情報を集める](#2-今までのチャネルの情報を集める)
3. [管理画面で、同じ番号とキーで取り込む](#3-管理画面で同じ番号とキーで取り込む)
4. [デバイスの送信先を Tomoshibi に向ける](#4-デバイスの送信先を-tomoshibi-に向ける)
5. [データが届いているか確かめる](#5-データが届いているか確かめる)
6. [過去のデータを取り込む（CSV がある場合）](#6-過去のデータを取り込むcsv-がある場合)

画面を使わずに、コマンドで取り込むこともできます（[別の方法: コマンドで取り込む](#別の方法-コマンドで取り込む)）。

## 1. Tomoshibi を起動して管理者を作る

まだ Tomoshibi を動かしていなければ、次のどれかの手引きで起動し、「最初のログイン」の手順で管理者を作ります。

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [Windows で Tomoshibi を動かす](quickstart-windows.md)
- [Raspberry Pi で Tomoshibi を動かす](quickstart-raspberrypi.md)
- [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md)

Tomoshibi を動かすパソコンや Raspberry Pi は、IP アドレスを固定しておきます（[Raspberry Pi の手引き](quickstart-raspberrypi.md#はじめに-ip-アドレスを固定する) を参照）。

## 2. 今までのチャネルの情報を集める

デバイスのプログラム（Arduino のスケッチ、Python のスクリプトなど）や手元のメモから、次の情報を書き出しておきます。

| 情報 | 説明 | 必要かどうか |
|---|---|---|
| チャネル番号（チャネル ID） | 数字 | 必要 |
| ライトキー | データを送るときのキー | 必要 |
| リードキー | データを読むときのキー | わからなければ空欄で OK（新しく作られます） |
| ユーザーキー | デバイスキーでチャネルを探す機能や、デバイスからのデータ削除に使っていた場合だけ | 使っていた場合 |
| デバイスキー | MAC アドレスなど、デバイスごとの文字列（1 チャネルに 4 個まで） | 使っていた場合 |
| データの名前 | d1〜d8 に付けていた名前（「温度」など） | なくても OK |

## 3. 管理画面で、同じ番号とキーで取り込む

管理者でログインし、画面上の「管理」を押して、「チャネルの取り込み」を開きます。
今まで使っていたチャネルを、同じ番号とキーのまま取り込む画面です。

![チャネルの取り込みの画面](../images/62-admin-import.png)

### チャネルの持ち主を決める

取り込んだチャネルは、誰か 1 人のアカウントのものになります（持ち主）。

- **自分（管理者）が持ち主になる**: 自分のメールアドレスを「持ち主のメールアドレス」に入れます。
- **ほかの人が持ち主になる**: その人のメールアドレスを入れます。アカウントがまだないときは、パスワードなしのアカウントが自動で作られます。あとで「管理」→「ユーザー」で、その人の「再設定リンク」を作って渡すと、本人がパスワードを決めてログインできます。

先にアカウントを作っておくこともできます。「管理」→「ユーザー」→「ユーザーを追加」で、メールアドレス、パスワード（任意）、権限を入れます。今までのユーザーキーを引き継ぐときは、「ユーザーキー（任意）」に入れます。

### 1 件ずつ取り込む

「1 件ずつ取り込む」の欄に入力して、「取り込む」を押します。

| 欄 | 入れるもの |
|---|---|
| チャネル番号 | 今まで使っていた番号 |
| 持ち主のメールアドレス | チャネルの持ち主のメールアドレス |
| ライトキー | 今までのライトキー |
| リードキー（任意） | 今までのリードキー。空欄なら新しく作ります |
| チャネル名（任意） | 一覧に表示する名前 |
| デバイスキー（任意） | 今までのデバイスキー。空白かカンマで区切って 4 つまで |
| ユーザーキー（任意） | 持ち主が使っていたユーザーキー（使っていた場合だけ） |
| データの名前（任意） | d1〜d8 の名前 |

画面の下に「取り込みの結果」が表示されます。

- 「結果」が「作成」なら、取り込めています。
- 「取り込めません」のときは、「説明」に理由が書かれています（すでに使われている番号、キーの形が正しくない、など）。直してから、もう一度「取り込む」を押します。
- 「16 文字の 16 進数ではありません。元のキーをそのまま使うときは問題ありません。」と出ることがあります。今までのキーをそのまま入れたのなら、気にしなくてかまいません。

チャネル番号を Tomoshibi が勝手に変えることはありません。同じ番号のチャネルがすでにあるときは、取り込めません。

### ファイルでまとめて取り込む

チャネルがたくさんあるときは、一覧を CSV ファイルに書いて、まとめて取り込めます。
1 行目は見出しで、2 行目からが 1 行に 1 チャネルです。

```csv
ch,owner,writeKey,readKey,name,d1,d2,devkeys
70001,taro@example.com,a1b2c3d4e5f60718,b2c3d4e5f6071829,温室,温度,湿度,AA:BB:CC:DD:EE:01
70002,taro@example.com,c3d4e5f607182930,,倉庫,温度,,AA:BB:CC:DD:EE:02;AA:BB:CC:DD:EE:03
```

| 見出し | 意味 |
|---|---|
| `ch` | 今までのチャネル番号（必須） |
| `owner` | 持ち主のメールアドレス（必須） |
| `writeKey` | 今までのライトキー（必須） |
| `readKey` | 今までのリードキー（空なら新しく作られます） |
| `name` | チャネルの名前 |
| `d1` ～ `d8` | データの名前（使う列だけ書けばかまいません） |
| `devkeys` | デバイスキー。いくつかあるときは `;` で区切ります |

- 文字コードは UTF-8 で保存します。Excel で作るときは「CSV UTF-8（コンマ区切り）」を選びます。
- 使わない列（たとえば `devkeys`）は、見出しごと消してもかまいません。
- ファイルは 60 KiB までです。大きいときは、いくつかに分けます。

「ファイルでまとめて取り込む」の「取り込むファイル」でファイルを選び、「<ファイル名> を取り込む」を押します。
チャネルは 1 件ずつ取り込まれます。問題のある行のチャネルだけが「取り込めません」になり、ほかのチャネルは取り込まれます。結果を見て、取り込めなかったものだけを直して取り込み直してください。

### 取り込めたか確かめる

持ち主のアカウントでログインし、「チャネル」を開きます。取り込んだチャネルが、同じ ID で一覧に表示されます。
キーは「表示」を押すと確かめられます。デバイスキーは、ユーザーメニュー（画面右上の名前）の「デバイスキー」で確かめられます。

## 4. デバイスの送信先を Tomoshibi に向ける

デバイスに Tomoshibi へデータを送らせる方法は 3 つあります。デバイスの種類によって、使える方法が変わります。

| 方法 | プログラムの書きかえ | 向いているデバイス |
|---|---|---|
| [方法 1: ライブラリの 1 行を変える](#方法-1-ライブラリの-1-行を変える) | 必要 | どれでも（いちばん確実） |
| [方法 2: LAN の DNS で ambidata.io を Tomoshibi に向ける](#方法-2-lan-の-dns-で-ambidataio-を-tomoshibi-に向ける) | 不要 | http で `ambidata.io` に送るもの（2020 年以降の Arduino 公式ライブラリ、Python / MicroPython など） |
| [方法 3: ルーターで古い IP アドレスを Tomoshibi に向ける](#方法-3-ルーターで古い-ip-アドレスを-tomoshibi-に向ける) | 不要 | IP アドレス `54.65.206.59` に送る古いもの（2019 年までの Arduino 公式ライブラリ、Node-RED のノードなど） |

どの方法でも、Tomoshibi は **80 番ポート**で受けている必要があります（Docker の手引きどおりなら、そうなっています）。
Windows でプログラムを直接動かしていて 8080 番ポートで動いている場合は、[Windows の手引き](quickstart-windows.md#3-80-番ポートと-8080-番ポート) を見てください。

### 方法 1: ライブラリの 1 行を変える

送信先をプログラムの中で Tomoshibi に変えて、書き込み直す（実行し直す）方法です。いちばん確実です。

**Python / MicroPython（公式モジュール）**: `am`（Ambient のオブジェクト）を作る行のすぐ後に、送信先を変える 1 行を足します。
`am.url` に送信先の URL が入っているので、その中の `ambidata.io` を Tomoshibi の IP アドレスに置きかえます。

```python
am.url = am.url.replace("ambidata.io", "192.168.1.10")
```

`print(am.url)` で、置きかわったことを確かめられます。
https で送る設定（`ssl=True`）は、Tomoshibi を独自ドメインと正式な証明書で HTTPS にしている場合（[VPS の手引き](quickstart-vps.md)）だけ使えます。その場合は、IP アドレスの代わりにドメイン名を書きます。LAN の中の Tomoshibi には、http で送ってください。

**Node.js（公式ライブラリ）**: 送信先は `am.host` に入っています。
先に `console.log(am.host)` で今の値を確かめ、同じ形のまま `ambidata.io` の部分を Tomoshibi の IP アドレスに変えます。

```js
console.log(am.host);
am.host = "192.168.1.10";
```

https で送る版のライブラリは、Tomoshibi を独自ドメインと正式な証明書で HTTPS にしている場合だけ使えます（ホストにはドメイン名を書きます）。

**Arduino（ESP32 / ESP8266 の公式ライブラリ）**: Arduino の `libraries` フォルダーにある Ambient のライブラリのファイルの中に、送信先のホスト名とポート番号を決めている定義があります。
ファイルの中から `ambidata.io`（古い版では `54.65.206.59`）を探し、その値を Tomoshibi の IP アドレスに書きかえます。ポート番号は 80 のままにします。そのあと、スケッチを書き込み直します。

- ホストは 17 文字以内にします（IP アドレスなら必ず収まります）。
- ライブラリのファイルを書きかえると、そのパソコンで作るすべてのスケッチの送信先が変わります。ライブラリを更新すると元に戻るので、そのときはもう一度書きかえます。

**Go のクライアント**: クライアントの設定で、スキームを `http`、ホストを Tomoshibi の IP アドレスにします。設定のしかたは、そのクライアントの説明を見てください。

**自分で書いたプログラム、curl、Node-RED の http request ノードなど**: URL の `ambidata.io`（または `54.65.206.59`）の部分を、Tomoshibi の IP アドレスに書きかえます。https は http にします（Tomoshibi を独自ドメインの HTTPS で動かしている場合は、ドメイン名にして https のままでもかまいません）。

```text
http://192.168.1.10/api/v2/channels/70001/data
```

### 方法 2: LAN の DNS で ambidata.io を Tomoshibi に向ける

家や会社の LAN の中で「`ambidata.io` の場所は Tomoshibi のパソコンです」と答えるように設定する方法です。
デバイスのプログラムは書きかえません。

使える条件:

- デバイスが http で `ambidata.io` に送っていること（2020 年以降の Arduino 公式ライブラリ、Python / MicroPython の公式モジュールなど）。
- デバイスが LAN のルーター（DHCP）から DNS サーバーの場所を受け取っていること。プログラムの中で DNS サーバー（たとえば 8.8.8.8）を決めているデバイスには効きません。

設定する場所は、LAN の DNS を担当している機器です。次のどれかで設定します。

**ルーター**: 機種によっては、管理画面に「DNS の静的エントリ」「ローカル DNS」「ホスト名の登録」などの設定があります。
`ambidata.io` に Tomoshibi の IP アドレス（例: `192.168.1.10`）を登録します。設定がない機種では、次の Pi-hole か dnsmasq を使います。

**Pi-hole**: 管理画面のローカル DNS レコード（Local DNS Records）の設定で、次の組み合わせを追加します。

| 項目 | 値 |
|---|---|
| Domain | `ambidata.io` |
| IP | `192.168.1.10` |

**dnsmasq**: 設定ファイル `/etc/dnsmasq.d/tomoshibi.conf` を作り、次の 1 行を書いて、dnsmasq を再起動します。

```text
address=/ambidata.io/192.168.1.10
```

```sh
sudo systemctl restart dnsmasq
```

**パソコンで動かしているスクリプトだけを向けたいとき**: そのパソコンの hosts ファイル（Mac・Linux は `/etc/hosts`、Windows は `C:\Windows\System32\drivers\etc\hosts`）に、次の 1 行を足します（管理者の権限が必要です）。

```text
192.168.1.10 ambidata.io
```

設定できたかは、同じ LAN のパソコンで確かめます。表示されるアドレスが Tomoshibi の IP アドレスなら OK です。

```sh
nslookup ambidata.io
```

設定のあと、デバイスを再起動すると、新しい送信先が使われます。

### 方法 3: ルーターで古い IP アドレスを Tomoshibi に向ける

古いファームウェア（2019 年までの Arduino 公式ライブラリやそのコピー、Node-RED のノード、古い Node.js ライブラリなど）は、名前ではなく IP アドレス `54.65.206.59` に直接送ります。
これは DNS では向けられないので、LAN のルーターで「`54.65.206.59` への通信を Tomoshibi に届ける」ように設定します。
ルーターの設定に慣れた人向けの方法です。ここでは 2 つの例を挙げます。

**例 A: Tomoshibi のパソコンにそのアドレスを追加し、ルーターに経路を設定する**（Tomoshibi を Linux や Raspberry Pi で動かしている場合）

Tomoshibi のパソコンで、アドレスを追加します（`eth0` は有線 LAN の名前です。Wi-Fi なら `wlan0`。`ip addr` で確かめられます）。

```sh
sudo ip addr add 54.65.206.59/32 dev eth0
```

このコマンドの設定は、再起動すると消えます。残すときは、OS のネットワーク設定（Raspberry Pi OS なら NetworkManager など）に、このアドレスを追加してください。

次に、ルーターの「静的ルーティング」の設定で、宛先 `54.65.206.59`（サブネットマスク `255.255.255.255`）の通信を、ゲートウェイ `192.168.1.10`（Tomoshibi のパソコン）に送るように登録します。

**例 B: ルーターで宛先を書きかえる（DNAT）**（iptables を使える Linux 系のルーターの場合）

```sh
iptables -t nat -A PREROUTING -d 54.65.206.59 -p tcp --dport 80 -j DNAT --to-destination 192.168.1.10:80
iptables -t nat -A POSTROUTING -s 192.168.1.0/24 -d 192.168.1.10 -p tcp --dport 80 -j MASQUERADE
```

2 行目は、デバイスと Tomoshibi が同じ LAN にあるときに、返事がデバイスに正しく戻るようにするための設定です。

### 向けられないもの

正直にお伝えすると、次のものは、方法 2 と方法 3 では Tomoshibi に向けられません。

- **https で送るクライアントで、送信先を設定できないもの**: `ambidata.io` の証明書は Tomoshibi では用意できない（用意してはいけない）ため、DNS やルーターで向けても通信できません。プログラムを書きかえて、送信先を Tomoshibi にする必要があります（方法 1）。
- **携帯回線（SIM）で通信するデバイス**: LAN の DNS もルーターも通らないので、方法 2・方法 3 は効きません。方法 1 で書きかえ、さらに Tomoshibi をインターネットから届く場所に置く必要があります。
- **クラウドから送ってくるもの**（Sigfox のコールバック、Google Apps Script、クラウドの IoT サービスの転送ルール、ノーコードのサービスなど）: 送り元が LAN の外なので、LAN の設定は届きません。
  インターネットから届く Tomoshibi と、送り元が https なら正しい証明書が必要です。[VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md) の手順で用意できます。そのうえで、各サービスの管理画面で送信先の URL を変えます。
  **LAN の中だけで動かしている Tomoshibi では、受け取れません。**

> **安全のための注意:** `ambidata.io` という名前も `54.65.206.59` というアドレスも、Tomoshibi のものではありません。
> 将来ほかの人の手に渡ると、移行していないデバイスは、キーを暗号化しないまま、その人のサーバーに送ってしまいます。
> 方法 2・方法 3 は移行までのつなぎと考え、ファームウェアを書き直す機会に、送信先を Tomoshibi に変え、キーも新しくすることをおすすめします。

## 5. データが届いているか確かめる

デバイスがデータを送ったら、届いているかを確かめます。

- 「チャネル」の一覧の「最終受信」の時刻が新しくなります。
- チャネル名を押すと、そのチャネルのボードが開きます。データが届くと、データの項目ごとに折れ線グラフが自動で作られます。

コマンドで確かめることもできます。同じ LAN のパソコンで、次のコマンドを実行します（`70001` とリードキーは自分の値に、`192.168.1.10` は Tomoshibi の IP アドレスに置きかえます）。
最新の 5 件が表示されます。Windows の PowerShell では、`curl` の代わりに `curl.exe` と入力します。

```sh
curl "http://192.168.1.10/api/v2/channels/70001/data?readKey=b2c3d4e5f6071829&n=5"
```

届いていれば、次のように表示されます。`created` は世界標準時（UTC）なので、日本時間より 9 時間前の時刻になります。

```text
[{"d1":24.1,"cmnt":"窓を開けた","created":"2026-11-30T13:20:06.019Z"},{"d1":23.5,"created":"2026-11-30T13:20:05.955Z"}]
```

`[]` と表示されたら、まだデータが届いていません。

デバイスの代わりに、パソコンから試しに 1 件送ってみることもできます（Mac・Linux・Raspberry Pi のターミナルで実行します）。`OK` と表示されれば受け付けられています。

```sh
curl -X POST -H "Content-Type: application/json" -d '{"writeKey":"a1b2c3d4e5f60718","d1":23.5}' http://192.168.1.10/api/v2/channels/70001/data
```

うまくいかないとき:

| 表示 | 考えられる原因 |
|---|---|
| `Forbidden` | キーが違います。取り込んだキーを確かめてください（[困ったとき](faq.md#デバイスに-403-forbidden-が返る)） |
| `Not Found` | そのチャネル番号が取り込まれていません（[困ったとき](faq.md#デバイスに-404-not-found-が返る)） |
| 何も返ってこない・つながらない | IP アドレスの間違い、Tomoshibi が止まっている、ファイアウォールで 80 番ポートが閉じている、など（[困ったとき](faq.md#デバイスからデータが届かない)） |

## 6. 過去のデータを取り込む（CSV がある場合）

Ambient からダウンロードしておいた CSV ファイルがあれば、そのデータをチャネルに戻せます。

1. 「チャネル」の一覧で、そのチャネルの行の「CSV 取り込み」を押します。
2. 「CSV ファイル」でファイルを選びます（64 MiB まで）。
3. 「時刻のタイムゾーン」を選びます。ファイルの時刻に「Z」などのタイムゾーンが付いていないときに使います。日本時間の時刻なら `Asia/Tokyo` のままにします。
4. 「内容を確認」を押すと、読み取った行数と最初の数行が表示されます。時刻と値が正しいか確かめます。
5. CSV の見出しをデータの名前にしたいときは、「CSV の見出しを、このチャネルのデータの名前にする」にチェックを入れます。
6. 「<行数> 行を取り込む」を押します。

まったく同じ行（同じ時刻・値・コメント）がすでにあるときは、その行は飛ばします。
間違えて取り込んだときは、「この取り込みを取り消す」を押すと、取り込んだ行をすべて削除できます。

## 別の方法: コマンドで取り込む

管理画面を使わずに、`tomoshibi` のコマンドでユーザーの作成やチャネルの取り込みができます。たくさんのチャネルを手順書どおりに取り込みたいときなどに使います。

> **大事:** これらのコマンドは、**Tomoshibi のサーバーを止めている間だけ**使えます。
> サーバーが動いている間は、次のようなエラーを表示して何もしません。そのときは、サーバーを止めてから、もう一度実行してください。
>
> ```text
> エラー: データディレクトリ /data は、動いている Tomoshibi サーバーが使っています。このコマンドは、サーバーを止めてから実行してください（例: docker compose stop、sudo systemctl stop tomoshibi）。…
> ```

### Docker で動かしている場合

コマンドは、`compose.yaml` がある `deploy/compose` フォルダーの中で実行します。`--data /data` は Docker の中でのデータの場所です。**必ず付けてください。**

```sh
docker compose stop
docker compose run --rm tomoshibi user create --data /data --email taro@example.com --name 太郎 --password-stdin --user-key 0a1b2c3d4e5f607182
docker compose run --rm tomoshibi channel create --data /data --owner taro@example.com --id 70001 --write-key a1b2c3d4e5f60718 --read-key b2c3d4e5f6071829 --name 温室 --field d1=温度 --field d2=湿度
docker compose run --rm tomoshibi device-key add --data /data --channel 70001 AA:BB:CC:DD:EE:01
docker compose run --rm tomoshibi channel list --data /data
docker compose start
```

- `user create` はパスワードを 2 回聞きます。入力した文字は画面に表示されません。8 文字以上にしてください。管理者にするときは `--admin` を付けます。ユーザーキーを使っていなかったときは `--user-key ...` を外します。
- `channel create` の `--read-key`、`--name`、`--field` は省略できます。`--id` と `--write-key` と `--read-key` を付けずに実行すると、番号とキーが新しく作られます。
- `docker compose run --rm` は、止めているサーバーとは別に、コマンド用のコンテナを一時的に動かして、終わったら片づける、という意味です。

CSV ファイル（[3 節](#ファイルでまとめて取り込む) と同じ形式）でまとめて取り込むときは、まず `--dry-run` で確かめてから取り込みます。
コマンドの取り込みは、ファイルの中に 1 つでも問題があると、何行目のどこが問題かを表示して **1 件も取り込みません**（画面の取り込みとは違います）。

```sh
docker compose stop
docker compose run --rm -T tomoshibi channel import --data /data --file - --dry-run < channels.csv
docker compose run --rm -T tomoshibi channel import --data /data --file - < channels.csv
docker compose start
```

Windows の PowerShell では `<` が使えないので、`cmd /c "docker compose run --rm -T tomoshibi channel import --data /data --file - --dry-run < channels.csv"` のように実行します。

データを CSV ファイルに書き出すこともできます（画面では、「チャネル」の一覧の「CSV」から書き出せます）。

```sh
docker compose stop
docker compose run --rm -T tomoshibi export csv --data /data --channel 70001 > data70001.csv
docker compose start
```

### プログラム単体（systemd）で動かしている場合

データの場所は `/var/lib/tomoshibi` です。コマンドは、サーバーと同じユーザー `tomoshibi` で実行します（`sudo -u tomoshibi` を付けます）。

```sh
sudo systemctl stop tomoshibi
sudo -u tomoshibi tomoshibi user create --data /var/lib/tomoshibi --email taro@example.com --name 太郎 --password-stdin
sudo -u tomoshibi tomoshibi channel create --data /var/lib/tomoshibi --owner taro@example.com --id 70001 --write-key a1b2c3d4e5f60718 --read-key b2c3d4e5f6071829 --name 温室 --field d1=温度
sudo -u tomoshibi tomoshibi channel list --data /var/lib/tomoshibi
sudo systemctl start tomoshibi
```

CSV ファイルでまとめて取り込むときは、`sudo -u tomoshibi tomoshibi channel import --data /var/lib/tomoshibi --file - < channels.csv` を使います。

### コマンドのエラー

| エラーの表示 | どうするか |
|---|---|
| 「動いている Tomoshibi サーバーが使っています」 | サーバーを止めてから、もう一度実行します（`docker compose stop` または `sudo systemctl stop tomoshibi`）。終わったら起動し直します |
| 「Tomoshibi のデータが見つかりません」 | `--data` の付け忘れか、場所の間違いです。Docker なら `--data /data`、プログラム単体なら `--data /var/lib/tomoshibi` です |
| 「チャネル番号 … はすでに使われています」 | そのチャネルは取り込み済みです。`channel list` で確かめてください |
| 「ユーザー … がいません」 | 先に `user create` でユーザーを作ります（コマンドの取り込みは、持ち主のアカウントを自動では作りません） |
| 「権限がありません」 | プログラム単体の場合は、`sudo -u tomoshibi` を付けて実行します |

## 関連する手引き

- [使い方](guide.md)
- [困ったとき（FAQ）](faq.md)
- [運用ガイド](operations.md)
- デバイス向け API の詳しい説明（英語）: [Tomoshibi device protocol compatibility](../spec/wire-protocol.md)
