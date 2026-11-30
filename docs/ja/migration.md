<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Ambient からの移行

> **下書き（プレビュー版向け）です。** 「（準備中）」と書いた手順は、まだできあがっていない機能に関わるもので、今は使えません。

今まで Ambient にデータを送っていたデバイスやプログラムを、自分で動かす Tomoshibi に送るようにする手順です。
今までのチャネル番号とキー（ライトキー、リードキーなど）を Tomoshibi に取り込めば、多くのデバイスはプログラムを書きかえずに、そのまま使い続けられます。

コマンドは、そのままコピーして貼り付けて使えます。
例に出てくるチャネル番号 `70001`、キー、メールアドレス `taro@example.com`、IP アドレス `192.168.1.10` は説明用の値です。自分の値に置きかえてください。

手順の流れ:

1. [Tomoshibi を起動する](#1-tomoshibi-を起動する)
2. [ユーザーを作り、チャネルを取り込む](#2-ユーザーを作りチャネルを取り込む)
3. [デバイスの送信先を Tomoshibi に向ける](#3-デバイスの送信先を-tomoshibi-に向ける)
4. [データが届いているか確かめる](#4-データが届いているか確かめる)
5. [データを CSV ファイルに書き出す](#5-データを-csv-ファイルに書き出す)

## 用意するもの

- 今まで使っていたチャネルの情報。デバイスのプログラム（Arduino のスケッチなど）や手元のメモに書いてあります。
  - チャネル番号（チャネル ID）
  - ライトキー（データを送るときのキー）
  - リードキー（データを読むときのキー。わからなければ空のままでかまいません。新しく作られます）
  - ユーザーキー（使っていた場合だけ。デバイスキーでチャネルを探す機能や、デバイスからのデータ削除に使います）
  - デバイスキー（使っていた場合だけ。MAC アドレスなど、デバイスごとの文字列です）
- Tomoshibi を動かすパソコンか Raspberry Pi。IP アドレスを固定しておきます（[Raspberry Pi の手引き](quickstart-raspberrypi.md#はじめに-ip-アドレスを固定する) を参照）。

## 1. Tomoshibi を起動する

まだ Tomoshibi を動かしていなければ、次のどちらかの手引きで起動します。

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [Raspberry Pi で Tomoshibi を動かす](quickstart-raspberrypi.md)

ブラウザーで `http://<Tomoshibi の IP アドレス>/healthz` を開いて `ok` と表示されれば、準備ができています。

## 2. ユーザーを作り、チャネルを取り込む

ユーザーの作成やチャネルの取り込みは、`tomoshibi` のコマンドで行います。

> **大事:** これらのコマンドは、**Tomoshibi のサーバーを止めている間だけ**使えます。
> サーバーが動いている間は、データの保存場所をサーバーが使っているので、コマンドは次のようなエラーを表示して何もしません。
>
> ```text
> エラー: データディレクトリ /data は、動いている Tomoshibi サーバーが使っています。このコマンドは、サーバーを止めてから実行してください（例: docker compose stop、sudo systemctl stop tomoshibi）。…
> ```
>
> そのときは、サーバーを止めてから、もう一度実行してください。
> （準備中）サーバーを動かしたままで同じことができる画面（Web の管理画面）は、これからのバージョンで用意します。

### Docker で動かしている場合

コマンドは、`compose.yaml` がある `deploy/compose` フォルダーの中で実行します。

**1. サーバーを止めます。**

```sh
docker compose stop
```

**2. 最初のユーザー（管理者）を作ります。**

```sh
docker compose run --rm tomoshibi user create --data /data --email taro@example.com --name 太郎 --password-stdin --admin
```

- パスワードを 2 回聞かれます。入力した文字は画面に表示されません。8 文字以上にしてください。
- `--data /data` は、Docker の中でのデータの保存場所です。このページの Docker のコマンドには、**必ず付けてください**。
  実行したあとに表示される `data:` の行が `/data` になっていることを確かめてください。
- `docker compose run --rm` は、止めているサーバーとは別に、コマンド用のコンテナを一時的に動かして、終わったら片づける、という意味です。

今までユーザーキーを使っていた場合は、最後に `--user-key` と今までのユーザーキーを付けます。

```sh
docker compose run --rm tomoshibi user create --data /data --email taro@example.com --name 太郎 --password-stdin --admin --user-key 0a1b2c3d4e5f607182
```

**3. チャネルを取り込みます。** 今までのチャネル番号とキーをそのまま使います。

```sh
docker compose run --rm tomoshibi channel create --data /data --owner taro@example.com --id 70001 --write-key a1b2c3d4e5f60718 --read-key b2c3d4e5f6071829 --name 温室 --field d1=温度 --field d2=湿度
```

| 指定 | 意味 |
|---|---|
| `--owner` | チャネルの持ち主（手順 2 で作ったユーザーのメールアドレス） |
| `--id` | 今までのチャネル番号 |
| `--write-key` | 今までのライトキー |
| `--read-key` | 今までのリードキー（省略すると新しく作られます） |
| `--name` | チャネルの名前（省略できます） |
| `--field` | データの名前。`d1=温度` のように書きます。いくつでも付けられます（省略できます） |

すでに使われているチャネル番号には取り込めません。番号を勝手に変えることもしません（エラーになります）。
新しいチャネルを作るときは、`--id` と `--write-key` と `--read-key` を付けずに実行すると、番号とキーが新しく作られます。

デバイスキーを使っていた場合は、チャネルごとに登録します（1 つのチャネルに 4 個まで）。

```sh
docker compose run --rm tomoshibi device-key add --data /data --channel 70001 AA:BB:CC:DD:EE:01
```

**4. 取り込めたか確かめます。**

```sh
docker compose run --rm tomoshibi channel list --data /data
```

チャネル番号、持ち主、名前、ライトキー、リードキー、デバイスキーが一覧で表示されます。

**5. サーバーを動かします。**

```sh
docker compose start
```

### チャネルがたくさんあるとき（CSV ファイルでまとめて取り込む）

チャネルの一覧を CSV ファイルに書いて、まとめて取り込めます。
`deploy/compose` フォルダーに `channels.csv` という名前で、次のようなファイルを作ります。
1 行目は見出しで、2 行目からが 1 行に 1 チャネルです。

```csv
ch,owner,writeKey,readKey,name,d1,d2,devkeys
70001,taro@example.com,a1b2c3d4e5f60718,b2c3d4e5f6071829,温室,温度,湿度,AA:BB:CC:DD:EE:01
70002,taro@example.com,c3d4e5f607182930,,倉庫,温度,,AA:BB:CC:DD:EE:02;AA:BB:CC:DD:EE:03
```

| 見出し | 意味 |
|---|---|
| `ch` | 今までのチャネル番号（必須） |
| `owner` | 持ち主のメールアドレス（必須。先に `user create` で作っておきます） |
| `writeKey` | 今までのライトキー（必須） |
| `readKey` | 今までのリードキー（空なら新しく作られます） |
| `name` | チャネルの名前 |
| `d1` ～ `d8` | データの名前（使う列だけ書けばかまいません） |
| `devkeys` | デバイスキー。いくつかあるときは `;` で区切ります |

- 文字コードは UTF-8 で保存します。Excel で作るときは「CSV UTF-8（コンマ区切り）」を選びます。
- 使わない列（たとえば `devkeys`）は、見出しごと消してもかまいません。

まず `--dry-run` を付けて、取り込める内容か確かめます。このときは何も変更しません。

```sh
docker compose stop
docker compose run --rm -T tomoshibi channel import --data /data --file - --dry-run < channels.csv
```

問題がなければ、`--dry-run` を外して取り込み、サーバーを動かします。

```sh
docker compose run --rm -T tomoshibi channel import --data /data --file - < channels.csv
docker compose start
```

- `--file -` と `< channels.csv` で、ファイルの中身をコマンドに渡します。`-T` は、そのために必要な指定です。
- Windows の PowerShell では `<` が使えないので、代わりに次のように実行します（`--dry-run` を外すときも同じ形です）。

  ```sh
  cmd /c "docker compose run --rm -T tomoshibi channel import --data /data --file - --dry-run < channels.csv"
  ```

- ファイルの中に 1 つでも問題があると、何行目のどこが問題かを表示して、**1 件も取り込みません**。直してから、もう一度実行してください。
  途中まで取り込まれて中途半端になることはありません。

### プログラム単体（systemd）で動かしている場合

[Raspberry Pi の手引きの方法 B](quickstart-raspberrypi.md#方法-b-プログラム単体で動かす準備中) で動かしている場合です。
データの保存場所は `/var/lib/tomoshibi` です。
コマンドは、サーバーと同じユーザー `tomoshibi` で実行します（`sudo -u tomoshibi` を付けます）。
付けずに実行すると、権限がないというエラーになるか、サーバーがデータを読めなくなることがあります。

```sh
sudo systemctl stop tomoshibi
sudo -u tomoshibi tomoshibi user create --data /var/lib/tomoshibi --email taro@example.com --name 太郎 --password-stdin --admin
sudo -u tomoshibi tomoshibi channel create --data /var/lib/tomoshibi --owner taro@example.com --id 70001 --write-key a1b2c3d4e5f60718 --read-key b2c3d4e5f6071829 --name 温室 --field d1=温度
sudo -u tomoshibi tomoshibi channel list --data /var/lib/tomoshibi
sudo systemctl start tomoshibi
```

CSV ファイルでまとめて取り込むときは、ファイルを `<` で渡します（`--file -` は「ファイルの中身を `<` で受け取る」という意味です）。

```sh
sudo systemctl stop tomoshibi
sudo -u tomoshibi tomoshibi channel import --data /var/lib/tomoshibi --file - --dry-run < channels.csv
sudo -u tomoshibi tomoshibi channel import --data /var/lib/tomoshibi --file - < channels.csv
sudo systemctl start tomoshibi
```

ユーザーキーとデバイスキーの付け方は、Docker の場合と同じです（`--user-key`、`device-key add`）。

自分のパソコンで `tomoshibi serve` を直接動かしている場合は、Ctrl+C でサーバーを止め、`serve` と同じ `--data` を付けてコマンドを実行します。

## 3. デバイスの送信先を Tomoshibi に向ける

デバイスに Tomoshibi へデータを送らせる方法は 3 つあります。デバイスの種類によって、使える方法が変わります。

| 方法 | プログラムの書きかえ | 向いているデバイス |
|---|---|---|
| [方法 1: ライブラリの 1 行を変える](#方法-1-ライブラリの-1-行を変える) | 必要 | どれでも（いちばん確実） |
| [方法 2: LAN の DNS で ambidata.io を Tomoshibi に向ける](#方法-2-lan-の-dns-で-ambidataio-を-tomoshibi-に向ける) | 不要 | http で `ambidata.io` に送るもの（2020 年以降の Arduino 公式ライブラリ、Python / MicroPython など） |
| [方法 3: ルーターで古い IP アドレスを Tomoshibi に向ける](#方法-3-ルーターで古い-ip-アドレスを-tomoshibi-に向ける) | 不要 | IP アドレス `54.65.206.59` に送る古いもの（2019 年までの Arduino 公式ライブラリ、Node-RED のノードなど） |

どの方法でも、Tomoshibi は **80 番ポート**で受けている必要があります（Docker の手引きどおりなら、そうなっています）。

### 方法 1: ライブラリの 1 行を変える

送信先をプログラムの中で Tomoshibi に変えて、書き込み直す（実行し直す）方法です。いちばん確実です。

**Python / MicroPython（公式モジュール）**: `am`（Ambient のオブジェクト）を作る行のすぐ後に、送信先を変える 1 行を足します。
`am.url` に送信先の URL が入っているので、その中の `ambidata.io` を Tomoshibi の IP アドレスに置きかえます。

```python
am.url = am.url.replace("ambidata.io", "192.168.1.10")
```

`print(am.url)` で、置きかわったことを確かめられます。https で送る設定（`ssl=True`）は使わないでください。Tomoshibi はまだ HTTPS で受けられません（準備中）。

**Node.js（公式ライブラリ）**: 送信先は `am.host` に入っています。
先に `console.log(am.host)` で今の値を確かめ、同じ形のまま `ambidata.io` の部分を Tomoshibi の IP アドレスに変えます。

```js
console.log(am.host);
am.host = "192.168.1.10";
```

https で送る版のライブラリは、Tomoshibi が HTTPS で受けられるようになるまで（準備中）使えません。

**Arduino（ESP32 / ESP8266 の公式ライブラリ）**: Arduino の `libraries` フォルダーにある Ambient のライブラリのファイルの中に、送信先のホスト名とポート番号を決めている定義があります。
ファイルの中から `ambidata.io`（古い版では `54.65.206.59`）を探し、その値を Tomoshibi の IP アドレスに書きかえます。ポート番号は 80 のままにします。そのあと、スケッチを書き込み直します。

- ホストは 17 文字以内にします（IP アドレスなら必ず収まります）。
- ライブラリのファイルを書きかえると、そのパソコンで作るすべてのスケッチの送信先が変わります。ライブラリを更新すると元に戻るので、そのときはもう一度書きかえます。

**Go のクライアント**: クライアントの設定で、スキームを `http`、ホストを Tomoshibi の IP アドレスにします。設定のしかたは、そのクライアントの説明を見てください。

**自分で書いたプログラム、curl、Node-RED の http request ノードなど**: URL の `ambidata.io`（または `54.65.206.59`）の部分を、Tomoshibi の IP アドレスに書きかえます。https は http にします。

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
  インターネットから届く Tomoshibi（公開サーバー、ルーターのポート転送、トンネルなど）と、送り元が https なら正しい証明書が必要です。そのうえで、各サービスの管理画面で送信先の URL を変えます。
  **LAN の中だけで動かしている Tomoshibi では、受け取れません。**（Tomoshibi の HTTPS 対応は準備中です）

> **安全のための注意:** `ambidata.io` という名前も `54.65.206.59` というアドレスも、Tomoshibi のものではありません。
> 将来ほかの人の手に渡ると、移行していないデバイスは、キーを暗号化しないまま、その人のサーバーに送ってしまいます。
> 方法 2・方法 3 は移行までのつなぎと考え、ファームウェアを書き直す機会に、送信先を Tomoshibi に変え、キーも新しくすることをおすすめします。

## 4. データが届いているか確かめる

デバイスがデータを送ったら、届いているかを確かめます。
同じ LAN のパソコンで、次のコマンドを実行します（`70001` とリードキーは自分の値に、`192.168.1.10` は Tomoshibi の IP アドレスに置きかえます）。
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
| `Forbidden` | キーが違います。`channel list` で取り込んだキーを確かめてください |
| `Not Found` | そのチャネル番号が取り込まれていません |
| 何も返ってこない・つながらない | IP アドレスの間違い、Tomoshibi が止まっている、ファイアウォールで 80 番ポートが閉じている、など |

## 5. データを CSV ファイルに書き出す

チャネルのデータを、Excel などで開ける CSV ファイルに書き出せます。
書き出しも、サーバーを止めている間に行います。

**Docker の場合**（`deploy/compose` フォルダーで実行します）:

```sh
docker compose stop
docker compose run --rm -T tomoshibi export csv --data /data --channel 70001 > data70001.csv
docker compose start
```

- 今いるフォルダーに `data70001.csv` ができます。
- `-T` は必ず付けてください。付けないと、ファイルの中身（改行など）が変わってしまうことがあります。
- Windows では、PowerShell の `>` も中身を変えてしまうことがあるので、2 行目は代わりに次のように実行します。

  ```sh
  cmd /c "docker compose run --rm -T tomoshibi export csv --data /data --channel 70001 > data70001.csv"
  ```

**プログラム単体（systemd）の場合**:

```sh
sudo systemctl stop tomoshibi
sudo -u tomoshibi tomoshibi export csv --data /var/lib/tomoshibi --channel 70001 > data70001.csv
sudo systemctl start tomoshibi
```

書き出す範囲や時刻の形は、次の指定で変えられます。

| 指定 | 意味 |
|---|---|
| `--from 2026-11-01` | この日から（その日を含む） |
| `--to 2026-11-30` | この日まで（その日を含む） |
| `--time utc` | 時刻を世界標準時（UTC）で書く。付けないと Tomoshibi の時間帯（ふつうは日本時間）で書きます |

できるファイルは、文字コード UTF-8（BOM 付き）、改行 CRLF で、Excel でそのまま開けます。
1 行目は見出しで、`created`（時刻）、データの名前（名前がなければ `d1` ～ `d8`）、位置情報があれば `lat`、`lng`、最後に `cmnt`（コメント）が並びます。
古いデータから順に並びます。

```text
created,温度,湿度,d3,d4,d5,d6,d7,d8,cmnt
2026-11-30 22:20:05.955,23.5,,,,,,,,
2026-11-30 22:20:06.019,24.1,,,,,,,,窓を開けた
```

## 困ったとき

| エラーの表示 | どうするか |
|---|---|
| 「動いている Tomoshibi サーバーが使っています」 | サーバーを止めてから、もう一度実行します（`docker compose stop` または `sudo systemctl stop tomoshibi`）。終わったら起動し直します |
| 「Tomoshibi のデータが見つかりません」 | `--data` の付け忘れか、場所の間違いです。Docker なら `--data /data`、プログラム単体なら `--data /var/lib/tomoshibi` です |
| 「チャネル番号 … はすでに使われています」 | そのチャネルは取り込み済みです。`channel list` で確かめてください |
| 「ユーザー … がいません」 | 先に `user create` でユーザーを作ります |
| 「権限がありません」 | プログラム単体の場合は、`sudo -u tomoshibi` を付けて実行します |

## 関連する手引き

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [Raspberry Pi で Tomoshibi を動かす](quickstart-raspberrypi.md)
- デバイス向け API の詳しい説明（英語）: [Tomoshibi device protocol compatibility](../spec/wire-protocol.md)
