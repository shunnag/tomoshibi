<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# 運用ガイド（バックアップ・復元・アップデート・設定）

Tomoshibi を動かし続けるための手引きです。管理者向けです。
コマンドは、そのままコピーして貼り付けて使えます。

- [データの置き場所](#データの置き場所)
- [1. バックアップ](#1-バックアップ)
- [2. 復元（バックアップから戻す）](#2-復元バックアップから戻す)
- [3. アップデート（新しいバージョンにする）](#3-アップデート新しいバージョンにする)
- [4. 設定を変える（環境変数・設定ファイル）](#4-設定を変える環境変数設定ファイル)
- [5. ログ（動作の記録）を見る](#5-ログ動作の記録を見る)
- [6. ディスクの空き容量](#6-ディスクの空き容量)
- [7. HTTPS](#7-https)
- [8. 古いデータを自動で消す（保存日数）](#8-古いデータを自動で消す保存日数)
- [9. 規模の目安（実測）](#9-規模の目安実測)

## データの置き場所

Tomoshibi のデータは、すべて 1 つのフォルダー（データディレクトリ）に入っています。

| 動かし方 | データディレクトリ |
|---|---|
| Docker | ボリューム `tomoshibi-data`（コンテナの中では `/data`） |
| プログラム単体（Linux・Raspberry Pi の systemd） | `/var/lib/tomoshibi` |
| Windows・Mac・Linux でプログラムを直接起動（systemd を使わない） | `--data` で指定したフォルダー（指定しないときは、起動したフォルダーの中の `tomoshibi-data`） |

データディレクトリの中身:

| 名前 | 中身 |
|---|---|
| `tomoshibi.db`（と `tomoshibi.db-wal`、`tomoshibi.db-shm`） | データベース。ユーザー、チャネル、データ、ボード、通知先など |
| `secrets.key` | このサーバーだけの鍵のファイル。通知先の設定やメールのパスワードは、この鍵で暗号化して保存しています（[下の説明](#secretskey-について)） |
| `tomoshibi.toml` | 設定ファイル（作った場合だけ。[4 節](#4-設定を変える環境変数設定ファイル)） |
| `backups` | バックアップ（管理画面で作ったものと自動で作ったもの） |
| `acme`、`tls` | HTTPS の証明書と鍵（HTTPS を使っている場合だけ） |
| `setup-code.txt` | 最初のセットアップのコード（セットアップが終わると使われません） |

## 1. バックアップ

### 管理画面で作る（おすすめ）

サーバーを動かしたままで作れます。

1. 管理者でログインし、画面上の「管理」を押して、「バックアップ」を開きます。
2. 「今すぐバックアップ」を押します。一覧に `tomoshibi-20261201-003000Z-manual.tar.gz` のような名前のファイルが増えます（名前の数字は、作った日時の世界標準時です）。
3. 一覧の「ダウンロード」を押して、自分のパソコンに保存します。
4. 保存したファイルを、USB メモリや NAS など、サーバーとは別の場所にもコピーしておきます。

![管理画面のバックアップ](../images/64-admin-backups.png)

バックアップのファイル（`.tar.gz`）に入っているもの:

- データベース（`tomoshibi.db`）
- `secrets.key`（通知先の設定を読み出すのに必要です。[下の説明](#secretskey-について)）
- `tomoshibi.toml`（ある場合だけ）

入っていないもの: `backups` フォルダー（ほかのバックアップ）、HTTPS の証明書（`acme`、`tls`）、ログ。証明書は、復元したあとに Tomoshibi が作り直したり取り直したりします。

> **大事:** バックアップには、パスワードの元になる情報やキー、`secrets.key` が入っています。人に渡したり、誰でも見られる場所に置いたりしないでください。

- サーバーの中のバックアップは、データディレクトリの `backups` フォルダーに置かれます（画面の「保存場所」に表示されます）。手動で作ったバックアップは自動では消えません。ディスクがいっぱいにならないよう、古いものは「削除」で消してください。

### secrets.key について

`secrets.key` は、このサーバーだけの「鍵」のファイルです。最初に起動したときに Tomoshibi が作ります。

- 通知先の大事な設定（Webhook の URL、LINE のトークンなど）とメール送信のパスワードは、この鍵でかぎをかけて（暗号化して）データベースに入れています。
- データベースを戻しても、同じ `secrets.key` がないと、かぎをかけた設定だけは読み出せません。通知先が「使えません」になり、URL やトークン、メールのパスワードを入れ直すことになります（[復元したあとに確かめること](#復元したあとに確かめること)）。ログイン、チャネルとキー、データ、ボードは、鍵がなくても使えます。
- データベース（`tomoshibi.db`）だけをコピーして戻すと、鍵がないので、Tomoshibi は新しい鍵を作ります。新しい鍵では、前の設定は読み出せません。
- 管理画面のバックアップ（`.tar.gz`）には、`secrets.key` もいっしょに入っています。バックアップのファイルを丸ごと保管していれば、別に保存する必要はありません。
- 鍵とデータベースがそろうと、通知先の設定を読み出せます。バックアップのファイルは、人に渡さないでください。

### 自動バックアップ

Tomoshibi は、はじめから毎日、自動でバックアップを作ります。中身は管理画面で作るバックアップと同じで、ファイル名の終わりが `-scheduled.tar.gz` になります（例: `tomoshibi-20261130-183000Z-scheduled.tar.gz`）。管理画面の「バックアップ」の一覧に並び、ダウンロードも同じようにできます。

- **作る時刻**: サーバーのタイムゾーン（「管理」→「設定」の「タイムゾーン」）で、毎日 3 時 30 分です。「毎週」にすると、日曜日の 3 時 30 分に作ります。
- **その時刻にサーバーが止まっていたとき**: 次に起動してから 1 時間たったところで作ります（前の自動バックアップから 1 日と 1 時間、「毎週」なら 7 日と 1 時間たっている場合）。作れなかったとき（ディスクがいっぱい、など）も、1 時間ごとにやり直します。
- **残す数**: 自動バックアップを作るたびに、古い自動バックアップを消します。残すのは、新しいほうから「残す日ごとのバックアップ」の日数分（既定 7 日）の、それぞれの日でいちばん新しいものと、「残す週ごとのバックアップ」の週数分（既定 4 週、月曜日から始まる週）の、それぞれの週でいちばん新しいものです。いちばん新しい自動バックアップは、残す数を 0 にしても消しません。手動のバックアップ（`-manual`）とアップデート前のバックアップ（`-pre-migration`）は消しません。
- **設定**: 「管理」→「設定」の「自動バックアップ」（しない・毎日・毎週）、「残す日ごとのバックアップ」、「残す週ごとのバックアップ」で変えます。
- **ログ**: 作ったときは `scheduled backup written`（`name=` がファイル名）、消したときは `old scheduled backup deleted`、失敗したときは `scheduled backup failed`（理由つき）と出ます（[5 節](#5-ログ動作の記録を見る)）。
- **作れていないあいだ**: 保存日数を決めているときは、前回の自動バックアップの時刻からあと自動バックアップができるまで、古いデータの自動削除を止めます（[8 節](#8-古いデータを自動で消す保存日数)）。空き容量が足りないために作れなかったときだけは、消すと空きが増えるので、削除を止めません。

> **大事:** 自動バックアップは、サーバーと同じディスクに置かれます。ディスクが壊れたり、サーバーをなくしたりすると、いっしょに失われます。ときどき管理画面からダウンロードして、USB メモリや NAS など、別の場所にも保存してください。

### サーバーを止めて丸ごとコピーする

データディレクトリを丸ごと保存する方法です。HTTPS の証明書なども含めて全部コピーできます。コピーの間はサーバーを止めます。

**Docker**（`deploy/compose` フォルダーで実行します。今いるフォルダーに `tomoshibi-full.tar.gz` ができます）:

```sh
docker compose stop
docker run --name tomoshibi-copy -v tomoshibi-data:/data:ro alpine:3 tar czf /tmp/tomoshibi-full.tar.gz -C /data .
docker cp tomoshibi-copy:/tmp/tomoshibi-full.tar.gz tomoshibi-full.tar.gz
docker rm tomoshibi-copy
docker compose start
tar tzf tomoshibi-full.tar.gz
```

- 2 行目でコンテナの中にコピーを作り、3 行目の `docker cp` で今いるフォルダーに取り出します。
- 最後の行で、ファイルの一覧（`./tomoshibi.db` など）が表示されれば、読めるファイルができています。
- [復元](#docker-の場合) でボリュームを切りかえたあとは、2 行目の `tomoshibi-data` を、今使っているボリュームの名前（`tomoshibi-data-restored` など）に置きかえます。

**プログラム単体（systemd）**（ホームフォルダーに `tomoshibi-full.tar.gz` ができます）:

```sh
sudo systemctl stop tomoshibi
sudo tar czf ~/tomoshibi-full.tar.gz -C /var/lib/tomoshibi .
sudo systemctl start tomoshibi
```

**Windows**: Tomoshibi のウィンドウで `Ctrl` + `C` を押して止め、`tomoshibi-data` フォルダーを丸ごと別の場所にコピーします。

## 2. 復元（バックアップから戻す）

バックアップのファイルから、データを元に戻す手順です。新しいパソコンやサーバーへ引っ越すときも、同じ手順を使います。

流れは 3 つだけです。

1. サーバーを止める
2. 復元のコマンド `tomoshibi backup restore` で、バックアップをデータディレクトリに戻す
3. サーバーを起動する

Docker では、サーバーを止めずに新しいボリュームへ戻してから切りかえます（[Docker の場合](#docker-の場合)）。

> **注意:** 復元すると、データはバックアップを作った時点に戻ります。バックアップのあとに届いたデータや、あとで変えた設定は戻りません。
> 今のデータは、別の名前のフォルダーにして残します（下の説明）。大事なデータが残っていないか、先に確かめてください。

ここでは、管理画面でダウンロードしたバックアップのファイル（自動バックアップでもかまいません）の名前を `tomoshibi-backup.tar.gz` に変えてから使います（ファイル名を変えないときは、コマンドの中の名前を実際の名前に置きかえてください）。

### 復元のコマンド

```sh
tomoshibi backup restore --from <バックアップ> --data <データディレクトリ> [--force]
```

- `--from` には、管理画面や自動バックアップの `.tar.gz` のファイル、データベースのファイル（`tomoshibi.db`）、または `tomoshibi.db` が入ったフォルダー（展開したバックアップなど。`secrets.key` と `tomoshibi.toml` が同じフォルダーにあれば、いっしょに戻します）を指定します。
- コマンドは、戻す前にバックアップを読んで確かめます（壊れたファイルや、データベースでないファイルは戻しません）。古いバージョンのバックアップは、今のバージョンの形に書きかえて戻します。
- `--data` のデータディレクトリがないか空のときは、そこに戻します。今のデータが入っているときは、`--force` を付けたときだけ入れかえます。そのとき、**今のデータは消さずに、同じ場所の `.tomoshibi-restore-`（Windows では `.tomoshibi-previous-`）で始まる名前のフォルダーに残し**、その場所を「復元前のデータ / Previous data:」の行に表示します。うまく動いたことを確かめてから消してください。
- `--force` で入れかえるときは、今までのバックアップ（`backups` フォルダー。バックアップのファイルには入っていません）、HTTPS の証明書（`acme`、`tls`）、設定ファイル `tomoshibi.toml`（バックアップのファイルに入っていないとき）を、復元したデータディレクトリに移して引き継ぎます。バックアップの保存場所（`backup.dir`）をデータディレクトリの中の別のフォルダー（例: `mybackups`）にしていたときは、そのフォルダーも引き継ぎます。保存場所は、今のデータの `tomoshibi.toml` かコマンドを実行したときの環境変数 `TOMOSHIBI_BACKUP_DIR`、どちらにもなければ今のデータベースの設定（管理画面で設定したもの）から読みます（systemd などの設定で環境変数として指定しているときは、同じ環境変数を付けてコマンドを実行します）。移したものは「前のデータから移したもの / Moved from the previous data:」の行に表示されます。
- 移せないものがあっても、ほかのものは全部移します。移せなかったものは「前のデータから移せなかったもの / Not moved from the previous data:」の行に理由といっしょに表示し、「復元そのものは完了しています」と表示してから、エラー（終了コード 1）で終わります。このとき、データディレクトリはもう復元したデータに入れかわっています。サーバーを起動する前に、表示されたものを復元前のデータのフォルダーから手で移してください。移せなかったものがマウントポイント（NAS や別のディスクをつないだ場所）のときは、移さずに、表示に従ってアンマウントし、復元したデータディレクトリの同じ名前の場所にマウントし直します。
- サーバーが動いているあいだは、「データディレクトリ … は使用中です」と表示して何もしません。先にサーバーを止めます。
- 「サーバーを止めて丸ごとコピーする」方法で作った `tomoshibi-full.tar.gz` は、このコマンドでは戻せません（証明書などのファイルも入っているため）。下の「手作業で戻す」の手順（Docker では「丸ごとコピー（`tomoshibi-full.tar.gz`）を戻すとき」）で戻します。

Docker では、データディレクトリがボリュームそのものなので、このコマンドでボリュームを入れかえることはできません。下の「Docker の場合」の手順で、このコマンドを使って新しいボリュームに戻してから切りかえます。

### Docker の場合

Docker では、**今のデータのボリューム（`tomoshibi-data`）には手を触れずに**、バックアップを新しいボリューム `tomoshibi-data-restored` に戻します。新しいボリュームで正しく起動することを確かめてから切りかえ、古いボリュームは、消してよいと決めるまで残しておきます。途中でうまくいかなくても、今のデータはそのまま残ります。

`tomoshibi-backup.tar.gz` を `deploy/compose` フォルダーに置き、そのフォルダーで、次の 1〜6 を順に実行します。コマンドは、Mac・Linux のターミナルでも、Windows の PowerShell でも同じです（違うところは書いてあります）。

#### 1. バックアップのファイルを確かめる

```sh
tar tzf tomoshibi-backup.tar.gz
```

`tomoshibi.db` と `secrets.key`（設定ファイルがあれば `tomoshibi.toml` も）が表示されれば、ファイルは読めます。
エラー（`Unexpected EOF`、`Truncated input file`、`not in gzip format` など）が出たときや、何も表示されないときは、ファイルが壊れているか、別のファイルです。**ここで止めて**、管理画面からもう一度ダウンロードしてください。
ファイルの大きさは、Mac・Linux では `ls -l tomoshibi-backup.tar.gz`、Windows では `dir tomoshibi-backup.tar.gz` で見られます。`tar` は Windows 10 以降に入っています。

#### 2. 新しいボリュームを作り、ファイルを入れる

```sh
docker volume create tomoshibi-data-restored
docker create --name tomoshibi-restore -v tomoshibi-data-restored:/restore alpine:3 sh -c "chown -R 65532:65532 /restore && chmod 700 /restore"
docker cp tomoshibi-backup.tar.gz tomoshibi-restore:/restore/backup.tar.gz
docker start -a tomoshibi-restore
docker rm tomoshibi-restore
```

- 1 行目で、新しい空のボリュームを作ります。今のボリューム `tomoshibi-data` は変わりません。
- 2〜5 行目で、バックアップのファイルを新しいボリュームにコピーし、持ち主を Tomoshibi のコンテナのユーザー（番号 65532）にします。ボリュームの名前、コンテナの番号と名前だけが表示され、エラーが出なければ成功です。
- `docker cp` は、パソコンのファイルを Docker に直接送ります。`-v "${PWD}:/backup"` のようにフォルダーをコンテナと共有する方法は、Docker がそのフォルダーを見られないとき（Mac の Colima や、共有するフォルダーを決めている Docker Desktop など）、エラーにならずに空のフォルダーになるので、ここでは使いません。

#### 3. 復元のコマンドで戻す

```sh
docker compose run --rm --no-deps -v tomoshibi-data-restored:/restore tomoshibi backup restore --from /restore/backup.tar.gz --data /restore/data
```

- 復元のコマンド（[上の説明](#復元のコマンド)）を、Tomoshibi のイメージで動かします。動いている Tomoshibi は止めなくてかまいません。
- `復元先 / Restored directory: /restore/data` と表示されれば成功です。
- `エラー / error:` と表示されたときは、ここで止めます。今のボリュームは変わっていません。

#### 4. 戻したファイルを新しいボリュームのいちばん上に移す

```sh
docker run --rm -v tomoshibi-data-restored:/restore alpine:3 sh -c "mv /restore/data/* /restore/ && rmdir /restore/data && rm /restore/backup.tar.gz && ls -l /restore"
```

最後に `secrets.key` と `tomoshibi.db`（と `tomoshibi.toml`）が表示されれば成功です。

続けて、今のボリュームにある今までのバックアップ（`backups`）と HTTPS の証明書（`acme`、`tls`）を、新しいボリュームにコピーしておきます（バックアップのファイルには入っていないためです）。ないものは飛ばします。証明書をコピーしておくと、証明書を取り直したり作り直したりせずにすみます。

```sh
docker run --rm -v tomoshibi-data:/old:ro -v tomoshibi-data-restored:/new alpine:3 sh -c 'cd /old && for d in backups acme tls; do if [ -d $d ]; then cp -a $d /new/; fi; done; ls -l /new'
```

#### 5. 新しいボリュームに切りかえる

`deploy/compose` フォルダーの `compose.override.yaml` に、次の 4 行を書きます。ファイルがないときは新しく作り、あるとき（ポート番号や HTTPS の設定など）は、いちばん下に書き足します。`volumes:` は、行の先頭から書きます（`services:` の中には入れません）。

```yaml
volumes:
  tomoshibi-data:
    name: tomoshibi-data-restored
    external: true
```

Windows ではメモ帳で編集し、「ファイルの種類」を「すべてのファイル」にしてから `compose.override.yaml` という名前で保存します。
`.env` に `COMPOSE_FILE` を書いている場合（HTTPS の設定）は、`compose.override.yaml` が自動では読み込まれません。`COMPOSE_FILE` の行の最後に `:compose.override.yaml`（Windows では `;compose.override.yaml`）を足してください。

切りかえて、起動したことを確かめます。

```sh
docker compose up -d
docker compose ps
```

- `docker compose up -d` で、Tomoshibi が新しいボリュームで起動し直します。`volume "tomoshibi-data" carries the compose label ... it is left untouched` という注意が出ることがあります。古いボリュームには手を付けずに残した、という意味なので、気にしなくてかまいません。
- `STATUS` の欄が `Up ... (healthy)` になれば正常です（30 秒ほどかかります）。

#### 6. 確かめて、古いボリュームをどうするか決める

[復元したあとに確かめること](#復元したあとに確かめること) を確かめます。

- **うまくいかないとき:** `compose.override.yaml` から 5 で書いた 4 行を消して `docker compose up -d` を実行すると、今までのボリューム（`tomoshibi-data`）のデータで起動します。
- **うまくいったとき:** `compose.override.yaml` の 4 行は、そのまま残します。消すと、Tomoshibi は古いボリュームで起動します。
- 古いボリューム `tomoshibi-data` は残っています。しばらく様子を見て、いらないと決めたら、次のコマンドで消します。**消したボリュームは元に戻せません。**

  ```sh
  docker volume rm tomoshibi-data
  ```

- もう一度復元するときは、新しいボリュームに別の名前（例: `tomoshibi-data-restored2`）を使います。手順の中の `tomoshibi-data-restored` をその名前に、4 の `tomoshibi-data:/old:ro` の `tomoshibi-data` を今使っているボリュームの名前（`tomoshibi-data-restored`）に置きかえます。

#### 丸ごとコピー（`tomoshibi-full.tar.gz`）を戻すとき

[サーバーを止めて丸ごとコピーする](#サーバーを止めて丸ごとコピーする) で作ったファイルは、復元のコマンドでは戻せません。1 の代わりに `tar tzf tomoshibi-full.tar.gz` で確かめ（`./tomoshibi.db` と `./secrets.key` が表示されれば読めます）、2〜4 の代わりに次のコマンドで新しいボリュームに展開してから、5 と 6 を同じように行います。今までのバックアップや証明書もファイルに入っているので、4 のコピーはいりません。

```sh
docker volume create tomoshibi-data-restored
docker create --name tomoshibi-restore -v tomoshibi-data-restored:/restore alpine:3 sh -c "tar xzf /restore/full.tar.gz -C /restore && rm /restore/full.tar.gz && chown -R 65532:65532 /restore && chmod 700 /restore && ls -l /restore"
docker cp tomoshibi-full.tar.gz tomoshibi-restore:/restore/full.tar.gz
docker start -a tomoshibi-restore
docker rm tomoshibi-restore
```

### プログラム単体（systemd）の場合

`tomoshibi-backup.tar.gz` をホームフォルダーに置いてから、次のコマンドを順に実行します。

```sh
sudo systemctl stop tomoshibi
sudo /usr/local/bin/tomoshibi backup restore --from ~/tomoshibi-backup.tar.gz --data /var/lib/tomoshibi --force
sudo chown -R tomoshibi:tomoshibi /var/lib/tomoshibi
sudo chmod 750 /var/lib/tomoshibi
sudo systemctl start tomoshibi
```

1. 2 行目で復元します。今のデータは `/var/lib/.tomoshibi-restore-123456789` のような名前のフォルダーに残り、その名前が「復元前のデータ / Previous data:」の行に表示されます。
2. 3 行目と 4 行目で、ファイルの持ち主を Tomoshibi のユーザー（`tomoshibi`）にします。**省略しないでください。** 省略すると、Tomoshibi がデータベースを読めずに起動できません。

うまく動いたことを確かめたら、表示された復元前のデータのフォルダーを消せます。消す前に、今までのバックアップが引き継がれていることを `sudo ls /var/lib/tomoshibi/backups` で確かめます。フォルダーの名前は、表示されたものに置きかえます。

```sh
sudo rm -r /var/lib/.tomoshibi-restore-123456789
```

#### 手作業で戻す

コマンドが使えないとき（`tomoshibi-full.tar.gz` を戻すときなど）は、次の手順で戻します。今のデータは `/var/lib/tomoshibi.old` という名前で残します。

```sh
sudo systemctl stop tomoshibi
sudo mv /var/lib/tomoshibi /var/lib/tomoshibi.old
sudo mkdir /var/lib/tomoshibi
sudo tar xzf ~/tomoshibi-backup.tar.gz -C /var/lib/tomoshibi
sudo chown -R tomoshibi:tomoshibi /var/lib/tomoshibi
sudo chmod 750 /var/lib/tomoshibi
sudo systemctl start tomoshibi
```

うまく動いたことを確かめたら、残しておいた古いデータを消せます。

```sh
sudo rm -r /var/lib/tomoshibi.old
```

### Windows の場合

Tomoshibi のウィンドウで `Ctrl` + `C` を押して止めます。
`tomoshibi-backup.tar.gz` を Tomoshibi のフォルダー（`tomoshibi.exe` があるフォルダー）に置き、PowerShell でそのフォルダーに移動してから、次のコマンドを順に実行します。

```powershell
.\tomoshibi.exe backup restore --from tomoshibi-backup.tar.gz --data .\tomoshibi-data --force
.\tomoshibi.exe serve --data .\tomoshibi-data
```

今のデータは、同じフォルダーの `.tomoshibi-previous-` で始まる名前のフォルダーに残ります（名前は「復元前のデータ / Previous data:」の行に表示されます）。うまく動いたことと、`tomoshibi-data` の `backups` フォルダーに今までのバックアップがあることを確かめたら、エクスプローラーで消せます。Mac や Linux でプログラムを直接起動している（systemd を使わない）場合も、`.\tomoshibi.exe` を `./tomoshibi` にして、同じコマンドで戻せます（今のデータは `.tomoshibi-restore-` で始まる名前のフォルダーに残ります）。

#### 手作業で戻す

コマンドが使えないとき（コピーしておいた `tomoshibi-data` フォルダーを戻すときなど）は、次の手順で戻します。今のデータは `tomoshibi-data.old` という名前で残します。コピーしておいたフォルダーを戻すときは、3 行目の代わりに、そのフォルダーを `tomoshibi-data` という名前で置きます。

```powershell
Rename-Item tomoshibi-data tomoshibi-data.old
mkdir tomoshibi-data
tar -xzf tomoshibi-backup.tar.gz -C tomoshibi-data
.\tomoshibi.exe serve --data .\tomoshibi-data
```

`tar` は Windows 10 以降に入っています。

### 復元したあとに確かめること

1. ログ（[5 節](#5-ログ動作の記録を見る)）に `tomoshibi started` と表示され、`setup_code` の行が出ていないこと（セットアップ済みのデータが戻っています）。
2. 今までのメールアドレスとパスワードでログインできること。
3. 「管理」→「システム」の件数（ユーザー・チャネル・ボード・データ）が、思ったとおりであること。
4. デバイスからデータが届くこと（「チャネル」の一覧の「最終受信」が新しくなります）。チャネル番号とキーは、バックアップのときのまま使えます。
5. 「通知先」の画面で、「使えません」と表示されていないこと。
6. 2 日より古いバックアップから戻したときは、保存日数を決めていれば、「管理」→「システム」に古いデータの自動削除を止めているという注意が出ます。時計が正しければ、サーバーが 48 時間動くと自動で再開し、何晩かかけて追いつきます（[8 節](#8-古いデータを自動で消す保存日数)）。

`secrets.key` が戻っていないと、通知先が「使えません」になり、「保存した設定を読み出せません」と表示されます。
そのときは、通知先を「編集」して、Webhook の URL や LINE のトークンなどを入力し直してください。メールの設定（`smtp.password`）も入力し直します。
ログイン、チャネルのキー、ユーザーキー、ボードは、`secrets.key` がなくてもそのまま使えます。

HTTPS を使っている場合:

- Let's Encrypt の証明書（`tls.mode` が `acme`）: 起動すると自動で取り直します。短い間に何度も取り直すと、Let's Encrypt の回数制限にかかることがあります。
- 自己署名の証明書（`selfsigned`）: 新しい証明書が作られます。ブラウザーで、もう一度警告が表示されます。

> **開発者向け:** この復元の手順（管理画面の API でバックアップを作ってダウンロードし、復元のコマンドで空のデータディレクトリに戻して起動し、ファイルの権限・ログイン・今までのキーでの送信・ユーザーキーとデバイスキーでの検索・CSV の取り込み・ボードとグラフ・通知先の読み出しを確かめる。`--force` で今のデータが復元前のデータのフォルダーに残ることも確かめる）は、`make restore-proof`（`cmd/tomoshibi/restore_proof_test.go`）で自動で確かめています。手作業で戻す手順（`tar xzf`）も、`make restore-proof`（`internal/app/restore_test.go`）で確かめています。

## 3. アップデート（新しいバージョンにする）

アップデートの前に、[1 節](#1-バックアップ) の手順でバックアップを取ってください。
新しいバージョンのリリースノートに「運用者の対応」が書かれているときは、先に読んでください。

新しいバージョンを初めて起動したとき、データベースの形が変わる場合は、Tomoshibi が自動で書きかえます。
書きかえたあとのデータは、古いバージョンでは使えないことがあります。古いバージョンに戻すときは、アップデートの前に取ったバックアップを、古いバージョンで復元します。

### Docker（ソースコードから作っている場合）

```sh
cd ~/tomoshibi/deploy/compose
git pull
docker compose up -d --build
```

### Docker（公開イメージを使っている場合）

`.env` で `TOMOSHIBI_IMAGE` を指定している場合です。

```sh
docker compose pull
docker compose up -d
```

古いイメージはディスクに残ります。空き容量が気になるときは `docker image prune` で消せます。

### プログラム単体（systemd）

新しいバージョンの配布ファイルを展開したフォルダーで、次のコマンドを実行します。

```sh
sudo systemctl stop tomoshibi
sudo install -m 0755 tomoshibi /usr/local/bin/tomoshibi
sudo systemctl start tomoshibi
```

### Windows

Tomoshibi のウィンドウで `Ctrl` + `C` を押して止め、`tomoshibi.exe` を新しいものに置きかえてから、もう一度起動します。`tomoshibi-data` フォルダーはそのまま使います。

### バージョンを確かめる

「管理」→「システム」の「バージョン」に表示されます。コマンドでは次のように確かめられます。

```sh
tomoshibi version
```

## 4. 設定を変える（環境変数・設定ファイル）

Tomoshibi の設定は 2 種類あります。

| 種類 | 例 | 変え方 | 反映 |
|---|---|---|---|
| 画面で変える設定 | タイムゾーン、アカウント登録、公開ボード、メール送信、通知 | 「管理」→「設定」 | 保存するとすぐ |
| 起動時の設定 | 待ち受けるポート、HTTPS、公開 URL、データの場所 | 起動オプション、環境変数、設定ファイル | サーバーの再起動 |

「管理」→「設定」の画面の下の「起動時の設定（変更不可）」に、今の起動時の設定が表示されます。

### 名前のつけ方

設定には `server.public_url` のような名前があります。

- **環境変数**: `TOMOSHIBI_` のあとに、名前を大文字にして `.` を `_` にしたものを付けます。例: `server.public_url` → `TOMOSHIBI_SERVER_PUBLIC_URL`。いくつかの値を並べる設定は、`,`（カンマ）で区切ります（例: `TOMOSHIBI_TLS_DOMAINS=tomoshibi.example.com,www.tomoshibi.example.com`）。
- **設定ファイル**: データディレクトリに `tomoshibi.toml` を置くと、起動のときに読み込みます。別の場所のファイルを使うときは、起動オプション `--config` でファイルを指定します。

同じ設定をいくつかの方法で指定したときは、次の順に優先されます。

**起動オプション（`--listen` など）＞ 環境変数 ＞ 設定ファイル ＞ 既定値**

よく使う設定:

| 設定 | 環境変数 | 例 | 意味 |
|---|---|---|---|
| `server.public_url` | `TOMOSHIBI_SERVER_PUBLIC_URL` | `https://tomoshibi.example.com` | 画面の正式なアドレス（利用者がブラウザーで開くアドレス）。メールのリンクなどにも使います |
| `http.listen` | `TOMOSHIBI_HTTP_LISTEN` | `:8080` | 待ち受けるアドレスとポート（既定は `:80`） |
| `tls.mode` | `TOMOSHIBI_TLS_MODE` | `acme` | HTTPS の方法（`off`、`acme`、`selfsigned`、`files`） |
| `tls.domains` | `TOMOSHIBI_TLS_DOMAINS` | `tomoshibi.example.com` | HTTPS の証明書の名前 |
| `tls.email` | `TOMOSHIBI_TLS_EMAIL` | `you@example.com` | Let's Encrypt に登録する連絡先 |
| `log.level` | `TOMOSHIBI_LOG_LEVEL` | `debug` | ログの細かさ（`debug`、`info`、`warn`、`error`） |
| `instance.timezone` | `TOMOSHIBI_INSTANCE_TIMEZONE` | `Asia/Tokyo` | サーバーのタイムゾーン（画面の「設定」の項目） |
| `notify.allow_private` | `TOMOSHIBI_NOTIFY_ALLOW_PRIVATE` | `true` | LAN の中の Webhook への通知を許可する（画面の「設定」の項目。[使い方](guide.md#lan-の中の送り先node-red-など)） |

オンとオフの設定は `true` と `false` で書きます。

> **`server.public_url` を決めるときの注意:** 決めたアドレス以外（たとえば `http://localhost/`）で画面を開くと、安全のための確認で、ログインや保存ができなくなります（「この操作は許可されていません。」と表示されます）。決めたら、画面はいつもそのアドレスで開いてください。80 番以外のポートで開くときは、`http://192.168.1.10:8080` のようにポート番号まで書きます。LAN の中だけで使うときも、決めておくことをおすすめします（下の説明）。IP アドレスで開くなら、`http://192.168.1.10` のように IP アドレスを決めます。

<!-- fix-auth: public_url -->
> **`server.public_url` を決めていないとき:** 決めていない間は、ブラウザが送るホスト名をそのまま信用します。ほかの機器から接続できるアドレスで待ち受けているときは、「管理」→「システム」に注意が表示されます。LAN の中でも、決められるときは決めてください。また、最初のセットアップは、サーバーの IP アドレス（例: `http://192.168.1.10/setup`）、`localhost`、または `server.public_url` のホスト名で開いたときだけ完了できます。`http://raspberrypi.local/` のような名前で開いたときは、IP アドレスで開き直すか、`server.public_url` を決めてください。
<!-- end fix-auth: public_url -->

すべての設定と既定値は、次のコマンドで一覧にできます。英語の説明は [Settings](../dev/settings.md) にあります。

```sh
tomoshibi config defaults
```

今使われている値と、それぞれがどこで決まったか（既定値、設定ファイルの何行目、環境変数、起動オプション）は、次のコマンドで確かめられます。パスワードなどは表示しません。

```sh
tomoshibi config show
```

Docker では `docker compose exec tomoshibi /usr/local/bin/tomoshibi config show` を使います。

設定の値が間違っていると（数字のところに文字を書いた、など）、Tomoshibi は起動せず、どの設定がどこで間違っているかを日本語と英語で表示します。直してから起動し直してください。知らない名前の設定は、警告を出して無視します。

設定ファイル `tomoshibi.toml` の例です。`[ ]` の中が名前の前半（`.` の前）、その下が後半です。

```toml
[server]
public_url = "https://tomoshibi.example.com"

[tls]
mode = "acme"
domains = ["tomoshibi.example.com"]
email = "you@example.com"

[instance]
timezone = "Asia/Tokyo"
```

`--data` で決めたデータディレクトリの中の `tomoshibi.toml` では、データディレクトリ（`storage.data_dir`）は変えられません。

> **画面で変える設定を、環境変数や設定ファイルで決めた場合:** その値が使われ、「管理」→「設定」の画面では変えられなくなります（読み取り専用で表示されます）。
> 画面で変えたいときは、環境変数や設定ファイルからその設定を消して、サーバーを再起動します。

### Docker で環境変数を使う

`deploy/compose` フォルダーに `compose.override.yaml` という名前のファイルを作ると、`docker compose` が自動で読み込みます（`compose.yaml` を直接書きかえると、`git pull` のときにぶつかることがあります）。

```yaml
services:
  tomoshibi:
    environment:
      TOMOSHIBI_INSTANCE_NAME: "理科室の Tomoshibi"
```

作ったら `docker compose up -d` で反映します。この例では、画面の左上に表示されるサーバーの名前が変わり、「管理」→「設定」の「サーバーの名前」は読み取り専用になります。

- `compose.yaml` の `environment:` にも、よく使う設定の例が `#` 付きで書かれています。
- コンテナの中で待ち受けるポート（8080 と 8443）とデータの場所（`/data`）は、イメージの中の環境変数で決まっています。これらは変えないでください。パソコン側のポートを変えるときは、`compose.override.yaml` に `ports: !override` を書きます（[Docker で始める](quickstart-docker.md#うまくいかないとき)）。
- HTTPS の追加設定（`compose.https.yaml`）は、`.env` の `TOMOSHIBI_DOMAIN` などを、`TOMOSHIBI_TLS_DOMAINS` などの環境変数にして渡します。`.env` に書いた変数は、そのままでは Tomoshibi に渡りません。
- すでに `compose.override.yaml` があるときは、同じファイルの `tomoshibi:` の下に `environment:` を書き足します。

### systemd で環境変数を使う

```sh
sudo systemctl edit tomoshibi
```

エディターが開きます。`### Anything between here and the comment below will become the contents of the drop-in file` の行と、`### Edits below this comment will be discarded` の行の間に、次の 2 行を書いて保存します（`nano` の場合は `Ctrl` + `O`、`Enter` で保存し、`Ctrl` + `X` で閉じます）。ほかの場所に書くと、保存されません。

```text
[Service]
Environment=TOMOSHIBI_SERVER_PUBLIC_URL=https://tomoshibi.example.com
```

```sh
sudo systemctl restart tomoshibi
```

設定ファイルを使うときは、`/var/lib/tomoshibi/tomoshibi.toml` に置き、持ち主を `tomoshibi` にします（`sudo chown tomoshibi:tomoshibi /var/lib/tomoshibi/tomoshibi.toml`）。

### Windows で環境変数を使う

PowerShell で、起動する前に指定します。

```powershell
$env:TOMOSHIBI_INSTANCE_NAME = "理科室の Tomoshibi"
.\tomoshibi.exe serve --data .\tomoshibi-data
```

設定ファイルを使うときは、メモ帳で `tomoshibi-data` フォルダーに `tomoshibi.toml` を作ります（文字コードは UTF-8）。

## 5. ログ（動作の記録）を見る

| 動かし方 | コマンド |
|---|---|
| Docker | `docker compose logs --tail 100`（`deploy/compose` フォルダーで） |
| systemd | `sudo journalctl -u tomoshibi -n 100` |
| Windows、またはプログラムを直接起動した場合 | Tomoshibi を起動したウィンドウ（ターミナル）に表示されます |

新しいログを流し続けて見るときは、Docker は `docker compose logs -f`、systemd は `sudo journalctl -u tomoshibi -f` を使います（`Ctrl` + `C` で終わります）。systemd のログは、`sudo` を付けないと `-- No entries --` と表示されて見えないことがあります。
Docker のログは、10 MB のファイル 3 つまで残ります。
原因を調べるために、もっと細かいログがほしいときは、`log.level` を `debug` にします（環境変数 `TOMOSHIBI_LOG_LEVEL=debug`。[4 節](#4-設定を変える環境変数設定ファイル)）。終わったら元に戻します。

よく出る表示:

| 表示 | 意味 |
|---|---|
| `tomoshibi started` | 起動しました。`listen=` が待ち受けているアドレス、`data=` がデータディレクトリです |
| `first-run setup` と `setup_code=` | 最初のセットアップのコードです |
| `*** ポート :80 を使えません` | 80 番ポートをほかのソフトが使っているか、80 番を使う権限がないので、8080 番で動いています（[困ったとき](faq.md#80-番ポートが使えない)） |
| `server.public_url is not set although other hosts can reach this server` | 画面の正式なアドレス（`server.public_url`）が決まっていない、という注意です（[4 節](#4-設定を変える環境変数設定ファイル)） |
| `repeated wrong keys from one client` | 間違ったキーの送信がくり返されています（[困ったとき](faq.md#デバイスに-403-forbidden-が返る)） |
| `free space on the data volume is below storage.min_free_bytes` | ディスクの空きが足りません（[6 節](#6-ディスクの空き容量)） |
| `ACME certificate ready` | HTTPS の証明書を取得しました |
| `ACME certificate not obtained yet` | HTTPS の証明書をまだ取得できていません（[VPS の手引き](quickstart-vps.md#うまくいかないとき)） |
| `shutting down`、`tomoshibi stopped` | 止まりました |

## 6. ディスクの空き容量

「管理」→「システム」の「データディレクトリ」に、使っている量と空きが表示されます。

- 空きが 256 MiB を下回ると、Tomoshibi はデータの受信を止め、デバイスに `507 Insufficient Storage` を返します。グラフの表示やデータの読み出しは続けます。ログには警告が出ます。この下限は `storage.min_free_bytes` で変えられます。
- 空きを作るには:
  - 「管理」→「バックアップ」で、古いバックアップを「削除」します（いちばん効きます）。
  - いらなくなったチャネルのデータを、チャネルの「設定」の「すべてのデータを削除」で消します（チャネルは残ります）。
  - 古いデータを自動で消すように、データの保存日数を決めます（[8 節](#8-古いデータを自動で消す保存日数)）。
  - 自動バックアップの残す数を減らします（[1 節](#自動バックアップ)）。
  - Docker では、アップデートで古くなったイメージを `docker image prune` で消せます。
- Raspberry Pi の microSD カードが小さいときは、USB の SSD を使うのがおすすめです（[Raspberry Pi の手引き](quickstart-raspberrypi.md#microsd-カードについてのアドバイス)）。

## 7. HTTPS

ブラウザーで画面を `https://` で開けるようにできます。デバイスからの送信は、HTTPS にしたあとも、今までどおり 80 番ポートの HTTP で届きます（`/api/v2` は HTTPS に転送しません）。

| 使い方 | 方法 | 手引き |
|---|---|---|
| インターネットに公開するサーバーで、自分のドメインを使う | Let's Encrypt の証明書を自動で取得・更新（`tls.mode` = `acme`） | [VPS/クラウドで動かす](quickstart-vps.md) |
| 家や会社の LAN の中だけで使う | Tomoshibi が作る自己署名証明書（`selfsigned`） | [Docker で始める](quickstart-docker.md#lan-の中で-https-を使う自己署名証明書) |
| 自分で用意した証明書を使う | 証明書と鍵のファイル（`files`、`tls.cert` と `tls.key`） | 下の説明 |

自分で用意した証明書を使うときは、`tls.mode` を `files` にし、`tls.cert` に証明書（チェーン）のファイル、`tls.key` に秘密鍵のファイルを指定します。
証明書を更新したら、Tomoshibi に読み込み直させます（再起動は要りません。この操作は `files` のときだけ使います。ほかの方法のときは Tomoshibi が止まります）。

```sh
sudo systemctl kill -s HUP tomoshibi
```

Docker では `docker compose kill -s HUP tomoshibi` を使います。

- HSTS（`tls.hsts`）は既定でオフです。ブラウザーから `http://` でデータを送る仕組みを使っているときや、自己署名の証明書のときは、オンにしないでください。
- nginx などのリバースプロキシの後ろで動かす方法は、[Running Tomoshibi behind a reverse proxy](../dev/reverse-proxy.md)（英語）にあります。

## 8. 古いデータを自動で消す（保存日数）

はじめは、届いたデータをいつまでも残します。データの保存日数を決めると、それより古いデータを、毎晩自動で消します。

- **サーバー全体**: 「管理」→「設定」の「データの保存日数」（`retention.days`）。0（既定）はいつまでも残します。
- **チャネルごと**: チャネルの「設定」の「このチャネルの制限（管理者のみ）」の「データの保存日数」。空欄のときはサーバー全体の設定を使い、0 にするとサーバー全体の設定にかかわらず、そのチャネルのデータはいつまでも残します。
- **消す時刻**: サーバーのタイムゾーンで毎晩 4 時（自動バックアップのあと）です。その時刻にサーバーが止まっていたときは、起動してから 1 時間たったところで消します。その時刻にサーバーのパソコンがスリープしていたときは、起きたあとに消します。
- **消すデータ**: 記録の時刻（`created`）が保存日数より古いデータです。2000 年より前の時刻のデータ（時刻を 0 からの経過時間で送るデバイスの記録など）は、Tomoshibi に届いた時刻で判断します。どちらの設定もないチャネル（保存日数が 0 のチャネル）のデータは消しません。
- 消すときは、少しずつ（5000 行ずつ）消すので、そのあいだもデータの受信は止まりません。消したあと、空いた領域の一部をディスクに返します。
- ログに `retention: old rows deleted`（`rows=` が消した件数、`channels=` が保存日数のあるチャネルの数）と出ます。

> **注意:** 消したデータは元に戻せません（消す前の自動バックアップからは戻せます）。保存日数を短くすると、その夜に、それより古いデータがまとめて消えます。

**消すのを待つとき**: 時計が狂っていると、残すはずのデータまで消えてしまいます。そのため、次のときは消すのを待ち、ログに `retention: run held`（理由つき。理由ごとに 1 回）と出します。条件がそろったところで消します。

- サーバーの時計が、前回の確認（1 分ごと）から 1 時間以上とんだとき（スリープから起きた、時計を変えた、など）。次の確認で時計が落ち着いていれば消します。
- 最後に時計を確かめた時刻から 48 時間以上たっているとき（サーバーが 2 日以上止まっていた、スリープしていた、時計が狂っている、2 日より古いバックアップから戻した）。最後に確かめた時刻はデータベースに残すので、再起動しても続きます。時計が（48 時間を超えて）とばずにサーバーが 48 時間動くと再開し、ログに `retention: the server has run for 48 hours without a large clock jump; pruning resumes` と出ます。スリープしていた時間は数えません。再起動すると 48 時間を数え直すので、48 時間より短い間隔で再起動していると再開しません。
- 自動バックアップをする設定で、前回の自動バックアップの時刻（3 時 30 分。「毎週」では日曜日の 3 時 30 分）からあと、自動バックアップができていないとき。自動バックアップは 1 時間ごとにやり直し、できたところで消します。ただし、空き容量が足りないために作れなかったとき（データの置き場所の空きが `storage.min_free_bytes` より少ないときも）は、消すと空きが増えるので、バックアップなしで消します（ログに `retention: pruning without a scheduled backup` と出ます）。
- 最後にデータが届いてから 2 日以上たっているとき。データがまた届くと消します。

**1 回に消す範囲**: 消す範囲は、前回より 48 時間分までしか進めません（前回の範囲はデータベースに残します）。時計が進んでいても、1 晩に余分に消えるのは 2 日分までです。長く止めたあとや、古いバックアップから戻したあとは、何晩かかけて追いつきます（ログに `retention: cutoff limited` と出ます）。

保存日数を決めているときは、消すのを待っているあいだ（時計とバックアップの理由のとき）と、範囲を 48 時間分までにしたときと、バックアップなしで消したときに、「管理」→「システム」に注意が表示されます。時計が狂っていないか確かめてください。

## 9. 規模の目安（実測）

ふつうの会社 1 社で使う規模（チャネル 200 個、1 年に 2,000 万〜1 億行）を想定して、どのくらいの速さで動くかを測りました。

- **マシン**: Apple Silicon の Mac（Apple M4 Max、CPU 16 個、メモリ 128 GB、内蔵 SSD）。測っているあいだ、同じ Mac でほかの作業も動いていました。
- **データ**: チャネル 200 個 × 10 万件（5 分ごと、約 1 年分。値は 1 件に 3〜5 個）で、合わせて 2,000 万行。データベース（`tomoshibi.db`）は 1.47 GiB（1 行あたり約 79 バイト）。
- **測り方**: 本物のサーバーを起動し、デバイスや画面と同じ HTTP の要求で測りました。同じ測定を 3 回くり返し、「中央値」は 3 回の中央値、「p95」（遅いほうから 5% のところ）は 3 回のうちいちばん悪い値です。
- **キャッシュなし**: データベースを OS のキャッシュ（メモリ）から追い出してからサーバーを起動し、まだ読んでいないチャネルを初めて読んだときです。再起動した直後に近い状態です。

| 読み方 | 返る件数 | キャッシュあり 中央値 | キャッシュあり p95 | キャッシュなし 中央値 | キャッシュなし p95 |
|---|---|---|---|---|---|
| デバイス: 最新 1 件（`n=1`） | 1 | 0.2 ms | 7 ms | 1.4 ms | 16 ms |
| デバイス: 最新 300 件（`n=300`） | 300 | 0.5 ms | 0.8 ms | 1.5 ms | 15 ms |
| デバイス: 1 日分（`date=`） | 288 | 0.5 ms | 12 ms | 1.4 ms | 7 ms |
| デバイス: 7 日分（`start` と `end`） | 2,017 | 2.4 ms | 11 ms | 5.2 ms | 49 ms |
| グラフ: 折れ線 300 点 | 300 | 0.6 ms | 1.1 ms | 2.1 ms | 16 ms |
| グラフ: 3,000 点 | 3,000 | 4.4 ms | 17 ms | 7.8 ms | 34 ms |
| グラフ: 3,000 点の 60 分ごとの平均 | 251 | 2.9 ms | 9 ms | 5.3 ms | 18 ms |
| グラフ: 30 日分の 60 分ごとの平均 | 721 | 8.1 ms | 17 ms | 15.9 ms | 55 ms |

| 項目 | 結果 |
|---|---|
| 起動してから応答するまで（`/healthz`） | 約 10 ms（キャッシュなしでも約 12 ms。3 回のうち 1 回だけ、いちばん遅いときに 95 ms） |
| 1 件ずつの送信（毎秒 20 件を 60 秒。そのあいだ読み込みを 4 本、休みなく続ける） | 中央値 0.9〜3.9 ms、p99 10〜61 ms、いちばん遅いもので 103 ms。エラーなし |
| 管理画面からのバックアップ | 23〜39 秒。ファイルは 295 MiB（データベースの約 20%）。作っているあいだ、一時的に 1.64 GiB（データベースの約 1.1 倍）の空きを使います |
| サーバーのメモリ（RSS） | 起動直後 約 18 MiB、読み込みのあと 約 93 MiB、いちばん多いときで 109〜165 MiB |

送信を測ったときの読み込み（毎秒 460〜1,190 回）は、1 社のボードがグラフを読みに来る回数よりずっと多く、負荷をかけた状態での数字です。

**この数字の読み方**

- ここの数字は約束ではありません。マシン、ディスク、データの形、同じマシンで動いているほかのもので変わります。
- Raspberry Pi では、CPU もディスク（とくに microSD カード）もずっと遅いので、ここより何倍も遅くなると考えてください。
- この Mac はメモリが多く、データベース全体が OS のキャッシュに入ります。メモリがデータベースより小さいマシンでは、「キャッシュなし」に近い時間になりがちです。
- 自分のマシンで測るには、ソースコードから `make build` のあと `go run ./bench/sizing` を実行します（[説明（英語）](../../bench/sizing/README.md)）。空きが 4 GB ほど要り、終わると作ったファイルを消します。

**おすすめの上限と、マシンや保存日数を見直すとき**

- 実測で確かめたのは、チャネル 200 個・2,000 万行（データベース約 1.5 GB）までです。この規模では、どの読み方も中央値は 16 ms 以下、送信は p99 でも 61 ms 以下でした。1 台の目安は「チャネル 200 個・1 年に 2,000 万行」（5 分ごとの送信で 1 年分）までとします。
- 保存日数を決めないと、この規模ではデータベースが 1 年に約 1.5 GB ずつ大きくなります。
- 1 年に 1 億行（チャネル 200 個が 1 分ごとに送る程度）は測っていません。1 行あたりの大きさからの見積もりでは、データベースが 1 年で約 7〜8 GB になり、バックアップの時間と、そのあいだに使う空きも約 5 倍になります。
- 次のどれかにあてはまったら、データの保存日数を決めて古いデータを消すか（[8 節](#8-古いデータを自動で消す保存日数)）、より速いディスク（SSD）とデータベースより多いメモリのマシンにすることを考えてください。
  - データベース（`tomoshibi.db`）が 3 GB（ここで測った大きさの 2 倍）を超えた。バックアップの時間はデータベースの大きさにほぼ比例するので、この Mac でも 1 分を超えはじめます（見積もり）
  - 管理画面からのバックアップに 1 分以上かかる
  - ディスクの空きが、データベースの大きさの 2 倍より少ない（バックアップを作るあいだ、データベースとほぼ同じ大きさの空きが要ります）
- ディスクは、データベースのほかにバックアップの分も見込みます。初期設定では自動バックアップが 10 個ほど残るので、今回のデータでは、バックアップだけで約 3 GB（データベースの約 2 倍）になります。

## 関連する手引き

- [困ったとき（FAQ）](faq.md)
- [使い方](guide.md)
- [Docker で始める](quickstart-docker.md)
- [手引きの一覧](README.md)
