// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { Messages } from "./ja";

// English is the secondary locale. The Messages type makes a missing or extra
// key a type error; i18n.test.ts checks the same at run time.
export const en: Messages = {
  app: {
    name: "Tomoshibi",
  },
  nav: {
    label: "Main menu",
    channels: "Channels",
    boards: "Boards",
    gallery: "Public boards",
    help: "Help",
  },
  home: {
    title: "Welcome to Tomoshibi",
    lead: "Software that charts the data your sensors send, on a server you run yourself.",
    status: "This is an early development build. Screens will be added step by step.",
  },
  placeholder: {
    title: "Coming soon",
    body: "This screen has not been built yet.",
  },
  notFound: {
    title: "Page not found",
    body: "Please check the address.",
    home: "Back to the start page",
  },
};
