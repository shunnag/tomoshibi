<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# 利用者向けドキュメント（日本語）

ここには利用者向けの手引き（インストール、移行、デバイスごとの設定、運用）を置きます。
内容は DESIGN.md 18 節の計画に沿って、順に書き足していきます。英語版は後回しです。

## 手引き

- [Docker で Tomoshibi を始める](quickstart-docker.md)
- [VPS/クラウドで動かす（独自ドメイン＋HTTPS）](quickstart-vps.md): 小さなサーバーの借り方、DNS、ファイアウォール、Let's Encrypt による HTTPS、バックアップ
- [Raspberry Pi で Tomoshibi を動かす](quickstart-raspberrypi.md)
- [Ambient からの移行](migration.md): ユーザーの作成、チャネル番号とキーの取り込み、デバイスの送信先の切りかえ、CSV への書き出し

## 参考（英語）

- [Tomoshibi device protocol compatibility](../spec/wire-protocol.md): デバイス向け API（`/api/v2`）の詳しい説明
