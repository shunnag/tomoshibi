<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Tomoshibi の手引き（日本語）

Tomoshibi は、IoT デバイスから送られたデータを受け取り、グラフにして見られるようにする、自分で動かすタイプのソフトウェアです。
Ambient 用に書いたデバイスのプログラムを、そのまま（または 1 行の変更で）使い続けられます。

> Tomoshibi は非公式のプロジェクトです。アンビエントデーター株式会社および Ambient とは一切関係がありません。

## はじめる

自分に合う方法を 1 つ選んでください。

| 方法 | 向いている人 |
|---|---|
| [Docker で始める](quickstart-docker.md) | Windows・Mac・Linux のパソコンで、手軽に動かしたい人（おすすめ） |
| [Windows で動かす](quickstart-windows.md) | Docker を入れずに、Windows のパソコン 1 台で試したい人 |
| [Raspberry Pi・Linux で動かす](quickstart-raspberrypi.md) | Raspberry Pi や Linux（Debian・Ubuntu）のパソコンを、データ受信専用のサーバーにしたい人。Docker なしでも動かせます |
| [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md) | インターネットから使いたい人、携帯回線やクラウドからデータを送りたい人 |

## 使う

- [Ambient からの移行](migration.md): 今までのチャネルを同じ番号とキーで取り込み、デバイスの送信先を Tomoshibi に向ける
- [使い方](guide.md): チャネル、キー、デバイスキー、ボードとグラフ、グラフの種類、共有・一般公開・キオスク表示、データモニター、通知先（LINE を含む）、CSV、アカウントと権限

## 運用する

- [運用ガイド](operations.md): バックアップと復元、アップデート、環境変数と設定ファイル、ログ、ディスクの空き容量、HTTPS
- [困ったとき（FAQ）](faq.md): データが届かない、403 や 404 が返る、時刻がずれる、80 番ポートが使えない、パスワードを忘れた

## 参考（英語）

- [Tomoshibi device protocol compatibility](../spec/wire-protocol.md): デバイス向け API（`/api/v2`）の詳しい説明
- [Settings](../dev/settings.md): 設定の一覧と、負荷や攻撃への備え
- [Running Tomoshibi behind a reverse proxy](../dev/reverse-proxy.md): リバースプロキシの後ろで動かす
