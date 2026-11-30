# Tomoshibi（灯）

IoTデータ可視化サービス「Ambient」の機能を再現する、セルフホスト型のオープンソースソフトウェアです。（開発中）

> **非公式プロジェクトです。** Tomoshibi はアンビエントデーター株式会社および Ambient とは一切関係がありません。
> 「Ambient」は同社の名称・サービス名です。

## 開発 / Development

開発中のソフトウェアです。現在はマイルストーン M0（土台づくり）の段階で、デバイスからの送信や画面はまだ動きません。
This is pre-release software at milestone M0 (foundations): the device API and the web UI are not functional yet.

必要なもの / Requirements: Go 1.27, Node.js 26 (npm 11).

```sh
make test      # Go の検査とテスト、Web 側の lint・型検査・単体テスト / Go vet and tests, web lint, type check, unit tests
make build     # bin/tomoshibi を作成（Web UI を内蔵） / build bin/tomoshibi with the embedded web UI
./bin/tomoshibi serve --listen 127.0.0.1:8080 --data ./tomoshibi-data
make vectors   # 互換性テストベクタの実行結果を表示 / run the compatibility vectors and print the table
```

- 互換性の方針と仕組み / compatibility approach: [docs/adr/0001-wire-layer.md](docs/adr/0001-wire-layer.md)
- 依存関係とバージョン / toolchain and pins: [docs/adr/0002-toolchain.md](docs/adr/0002-toolchain.md)
- テストベクタの形式 / vector format: [docs/dev/vectors.md](docs/dev/vectors.md)
- ネットワークなしでのビルド / offline builds: [docs/dev/offline-build.md](docs/dev/offline-build.md)
- 今後の予定 / roadmap: [docs/ROADMAP.md](docs/ROADMAP.md)
- 参加方法 / contributing: [CONTRIBUTING.md](CONTRIBUTING.md), [CLEANROOM.md](CLEANROOM.md), [SECURITY.md](SECURITY.md)

## ライセンス

Tomoshibi は次のどちらかのライセンスを選んで利用できます（デュアルライセンス）。

- MIT License（[LICENSE-MIT](LICENSE-MIT)）
- Apache License 2.0（[LICENSE-APACHE](LICENSE-APACHE)）

Copyright (c) 2026 shunnag
