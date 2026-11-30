// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
// Japanese is the primary locale. Every string here is original wording
// written for Tomoshibi (CLEANROOM.md). The type of this object defines the
// key set that every other locale must provide (see en.ts and i18n.test.ts).
export const ja = {
  app: {
    name: "Tomoshibi",
  },
  nav: {
    label: "メインメニュー",
    channels: "チャネル",
    boards: "ボード",
    gallery: "公開ボード",
    help: "ヘルプ",
  },
  home: {
    title: "Tomoshibi へようこそ",
    lead: "センサーから届いたデータを、自分のサーバーでグラフにして見られるようにするソフトウェアです。",
    status: "現在は開発の初期段階です。画面はこれから順に追加されます。",
  },
  placeholder: {
    title: "準備中",
    body: "この画面はまだ作られていません。",
  },
  notFound: {
    title: "ページが見つかりません",
    body: "アドレスが正しいか確認してください。",
    home: "トップへ戻る",
  },
};

type Shape<T> = { readonly [K in keyof T]: T[K] extends string ? string : Shape<T[K]> };

/** Messages is the key structure every locale must implement. */
export type Messages = Shape<typeof ja>;
