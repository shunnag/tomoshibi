# Tomoshibi（灯）

Tomoshibi は、IoT デバイスから送られたデータを受け取り、グラフにして見られるようにする、オープンソースのソフトウェアです。
サービスを終えた IoT データ可視化サービス「Ambient」の代わりに、自分のパソコンや Raspberry Pi、サーバーで動かせます。
Ambient 用に書いたデバイスのプログラムは、そのまま（または送信先の 1 行を変えるだけで）使い続けられます。

> **非公式プロジェクトです。** Tomoshibi はアンビエントデーター株式会社および Ambient とは一切関係がありません。
> 「Ambient」は同社の名称・サービス名です。

![ボードの例](docs/images/21-board.png)

[English](#english) · [手引き（日本語）](docs/ja/README.md) · [ライセンス](#ライセンス--license)

## できること

- **今までのデバイスがそのまま使える**: Ambient と同じ送り方（`/api/v2`）でデータを受け取ります。Arduino（ESP32・ESP8266）、Python・MicroPython、Node.js、Node-RED などのライブラリで、そのまま送れます（送信先だけ Tomoshibi に向けます）。
  ![チャネルの一覧](docs/images/10-channels.png)
- **同じ番号とキーで引っ越せる**: 今までのチャネル番号、ライトキー、リードキー、ユーザーキー、デバイスキーを、管理画面から取り込めます。
  ![チャネルの取り込み](docs/images/62-admin-import.png)
- **ボードとグラフ**: 折れ線、縦棒、積み上げ、散布図、地図、稼働状況、メーター、数値表示、データ一覧、状態表示、箱ひげ図など、15 種類のグラフをボードに自由に並べられます。
  ![ボードの編集](docs/images/22-board-edit.png)
- **わかりやすいグラフの設定**: 件数と日付、集計、左右の軸、見た目の順にまとまった設定画面です。
  ![グラフの設定](docs/images/24-chart-settings.png)
- **共有と公開**: ボードを非公開・メンバーに公開・一般公開から選べます。壁掛けディスプレイ向けのキオスク用リンクも作れます。
  ![共有の画面](docs/images/26-share.png)
- **データモニターと通知**: データが届かないときや、値が条件を満たしたときに、Slack、Discord、Microsoft Teams、ntfy、Webhook、メール、LINE（Messaging API）で知らせます。
  ![データ監視](docs/images/41-monitors-data.png)
- **デバイスキー**: 同じプログラムを書き込んだ何台ものデバイスが、それぞれ自分のチャネルを見つけられます。
  ![デバイスキー](docs/images/15-device-keys.png)
- **CSV の書き出しと取り込み**: データを Excel で開ける CSV に書き出し、CSV から取り込めます。
  ![CSV の取り込み](docs/images/14-import-dialog.png)
- **アカウントと管理**: 管理者・メンバー・閲覧のみの権限、招待リンク、設定画面、バックアップ。
  ![バックアップ](docs/images/64-admin-backups.png)
- **スマートフォンでも見やすい**: せまい画面では、メニューが 1 つのボタンにまとまります。
  ![スマートフォンの画面](docs/images/31-menu-390.png)

このほか、画面を HTTPS で開けるようにもできます（Let's Encrypt の証明書の自動取得と更新、LAN 向けの自己署名証明書）。デバイスは今までどおり HTTP で送れます。

## はじめ方（3 通り）

| 方法 | 向いている人 | 手引き |
|---|---|---|
| 1. Docker | Windows・Mac・Linux のパソコンで手軽に（おすすめ） | [Docker で始める](docs/ja/quickstart-docker.md) |
| 2. プログラム単体 | Docker を入れずに、Windows のパソコンや Raspberry Pi、Linux のパソコンで | [Windows で動かす](docs/ja/quickstart-windows.md)、[Raspberry Pi・Linux で動かす](docs/ja/quickstart-raspberrypi.md) |
| 3. VPS・クラウド | インターネットから使う、独自ドメインと HTTPS で | [VPS/クラウドで動かす](docs/ja/quickstart-vps.md) |

どの方法でも、最初に起動したときに表示される「セットアップコード」を画面に入力して、管理者のアカウントを作ります。

## Ambient からの移行（3 ステップ）

1. **Tomoshibi を起動して、管理者を作る**（上の「はじめ方」の手引き）。
2. **今までのチャネルを取り込む**: 「管理」→「チャネルの取り込み」で、チャネル番号とキーをそのまま入力します。たくさんあるときは CSV ファイルでまとめて取り込めます。
3. **デバイスの送信先を Tomoshibi に向ける**: プログラムの送信先を 1 行変えるか、LAN の DNS やルーターの設定で、プログラムを変えずに向けます。

くわしくは [Ambient からの移行](docs/ja/migration.md) を見てください。

## 手引き（日本語）

- [手引きの一覧](docs/ja/README.md)
- [使い方](docs/ja/guide.md): チャネル、キー、ボードとグラフ、グラフの種類、共有、データモニター、通知先、CSV、アカウント
- [運用ガイド](docs/ja/operations.md): バックアップと復元、アップデート、設定（環境変数・設定ファイル）、ログ、ディスク、HTTPS
- [規模の目安（実測）](docs/ja/operations.md#9-規模の目安実測): チャネル 200 個・2,000 万行で測った速さと、おすすめの上限
- [困ったとき（FAQ）](docs/ja/faq.md)
- [今後の予定（英語）](docs/ROADMAP.md)

## English

Tomoshibi ("lamp") is a self-hosted, open-source replacement for Ambient, the discontinued IoT data
visualization service. It accepts the Ambient device protocol (`/api/v2`), so existing sketches and
client libraries keep working unchanged or with their host changed, and it imports channels with their
original ids and keys. It is a single Go binary with an embedded web UI (Docker image and Compose files
in [deploy/](deploy/README.md)).

**Tomoshibi is an unofficial project, not affiliated with AmbientData Inc. or Ambient.**

- Features: channels with write, read, user and device keys; boards with fifteen chart and tile types;
  sharing (private, members, public), kiosk links and a public gallery; alive and data monitors with
  notifications (Slack-compatible webhooks, JSON webhooks with Discord, Teams and ntfy presets, e-mail,
  LINE Messaging API); CSV export and import; accounts with roles and invitations; admin settings,
  channel import and backups; built-in HTTPS (Let's Encrypt, own certificate files or self-signed).
- Getting started: Docker Compose ([deploy/README.md](deploy/README.md)), release archives for Linux
  (amd64, arm64, armv7), Windows and macOS, or the container image. The user guides are in Japanese
  ([docs/ja](docs/ja/README.md)); an English translation is deferred.
- Device protocol: [docs/spec/wire-protocol.md](docs/spec/wire-protocol.md). Settings and hardening:
  [docs/dev/settings.md](docs/dev/settings.md). Roadmap: [docs/ROADMAP.md](docs/ROADMAP.md).

## 開発 / Development

必要なもの / Requirements: Go 1.27, Node.js 26 (npm 11).

Windows 用のバイナリは、GitHub の Windows 環境（windows-latest）の CI で、テストと実際の起動（送受信・バックアップ・復元）を確かめています。一般の Windows パソコンでの確認報告はまだありません。 / Windows builds are tested in CI on GitHub-hosted windows-latest (unit tests and a binary smoke test including backup and restore); no reports from regular Windows PCs yet.

```sh
make test           # Go の検査とテスト、Web 側の lint・型検査・単体テスト / Go vet and tests, web lint, type check, unit tests
make build          # bin/tomoshibi を作成（Web UI を内蔵） / build bin/tomoshibi with the embedded web UI
./bin/tomoshibi serve --listen 127.0.0.1:8080 --data ./tomoshibi-data
make lint           # 書式、golangci-lint、SPDX、クリーンルーム検査、リンク検査ほか / formatting, linters, SPDX, clean-room scan, link check
make e2e            # 実際のバイナリに対する画面の E2E テスト / end-to-end test of the web UI against the real binary
make vectors        # 互換性テストベクタの実行結果を表示 / run the compatibility vectors and print the table
make restore-proof  # バックアップから空のデータディレクトリへの復元を確かめる / backup and restore into an empty data directory
```

- 参加方法 / contributing: [CONTRIBUTING.md](CONTRIBUTING.md), [CLEANROOM.md](CLEANROOM.md), [SECURITY.md](SECURITY.md)
- 互換性の方針と仕組み / compatibility approach: [docs/adr/0001-wire-layer.md](docs/adr/0001-wire-layer.md)
- 依存関係とバージョン / toolchain and pins: [docs/adr/0002-toolchain.md](docs/adr/0002-toolchain.md)
- テストベクタの形式 / vector format: [docs/dev/vectors.md](docs/dev/vectors.md)
- ネットワークなしでのビルド / offline builds: [docs/dev/offline-build.md](docs/dev/offline-build.md)
- リバースプロキシの後ろで動かす / behind a reverse proxy: [docs/dev/reverse-proxy.md](docs/dev/reverse-proxy.md)

## 状態 / Status

最初のリリース v0.1.0 を公開しました。デバイス向けの API は、互換性テストベクタ（`make vectors`）とクライアントの実機テスト（[compat-tests](compat-tests/README.md)）で確かめています。
The first release, v0.1.0, is out. The device API is checked by the compatibility
vectors and the client lab.

## ライセンス / License

Tomoshibi は次のどちらかのライセンスを選んで利用できます（デュアルライセンス）。
Tomoshibi is dual-licensed under either of:

- MIT License（[LICENSE-MIT](LICENSE-MIT)）
- Apache License 2.0（[LICENSE-APACHE](LICENSE-APACHE)）

Copyright (c) 2026 shunnag
