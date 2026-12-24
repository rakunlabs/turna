// Page customization, written into index.html by the login middleware from its
// `ui` configuration. Absent in the dev server, where the defaults apply.
import { derived, get, writable } from "svelte/store";
import en from "../locales/en.json";

type Translation = {
  name?: string;
  title?: string;
  subtitle?: string;
  texts?: Record<string, string>;
};

export type UIConfig = {
  logo?: string;
  logo_dark?: string;
  layout: "center" | "split";
  subtitle?: string;
  links?: { text: string; url: string }[];
  lang: string;
  languages: string[];
  /** Hide the language menu and ignore an earlier choice. */
  language_lock?: boolean;
  translations?: Record<string, Translation>;
};

const readConfig = (): UIConfig => {
  const content = document.getElementById("turna-ui")?.textContent;

  return content ? JSON.parse(content) : { layout: "center", lang: "en", languages: ["en"] };
};

export const ui = readConfig();

// English is part of the bundle, the other languages load on demand.
const locales = import.meta.glob<Record<string, string>>(
  ["../locales/*.json", "!../locales/en.json"],
  { import: "default" },
);

const names: Record<string, string> = {
  "en": "English",
  "de": "Deutsch",
  "es": "Español",
  "fr": "Français",
  "it": "Italiano",
  "nl": "Nederlands",
  "pl": "Polski",
  "pt-BR": "Português (Brasil)",
  "tr": "Türkçe",
  "ru": "Русский",
  "zh-CN": "简体中文",
  "zh-TW": "繁體中文",
  "ja": "日本語",
  "ko": "한국어",
};

const languageName = (code: string) => {
  const name = ui.translations?.[code]?.name ?? names[code];
  if (name) return name;

  try {
    return new Intl.DisplayNames([code], { type: "language" }).of(code) ?? code;
  } catch {
    return code;
  }
};

export const languages = ui.languages.map((code) => ({ code, name: languageName(code) }));

const languageKey = "login-lang";

/** Closest configured language: exact, same script (zh-HK → zh-TW), same language. */
const matchLanguage = (tag: string): string | undefined => {
  const exact = ui.languages.find((code) => code.toLowerCase() === tag.toLowerCase());
  if (exact) return exact;

  try {
    const wanted = new Intl.Locale(tag).maximize();
    const related = ui.languages
      .map((code) => ({ code, locale: new Intl.Locale(code).maximize() }))
      .filter(({ locale }) => locale.language === wanted.language);

    return (related.find(({ locale }) => locale.script === wanted.script) ?? related[0])?.code;
  } catch {
    // not a language tag
    return undefined;
  }
};

const detectLanguage = (): string => {
  const params = new URLSearchParams(window.location.search);
  let stored: string | null = null;
  try {
    if (!ui.language_lock) stored = localStorage.getItem(languageKey);
  } catch {
    // storage unavailable
  }

  const wanted = [
    params.get("lang"),
    stored,
    ...(params.get("ui_locales") ?? "").split(" "),
    ...navigator.languages,
  ];
  for (const tag of wanted) {
    const code = tag && matchLanguage(tag);
    if (code) return code;
  }

  return ui.lang;
};

type Active = { code: string; texts: Record<string, string>; translation: Translation };

const active = writable<Active>({ code: "en", texts: en, translation: {} });

const loadLanguage = async (code: string) => {
  let texts: Record<string, string> = {};
  try {
    texts = (await locales[`../locales/${code}.json`]?.()) ?? {};
  } catch (reason) {
    // signing in in English beats a blank page
    console.error(reason);
  }

  const translation = ui.translations?.[code] ?? {};
  active.set({ code, texts: { ...en, ...texts, ...translation.texts }, translation });
  document.documentElement.lang = code;
};

export const language = derived(active, ({ code }) => code);

/** Title and subtitle of the active language. */
export const translation = derived(active, (value) => value.translation);

/** Loads the language of the visitor, call it before the first render. */
export const initLanguage = () => loadLanguage(detectLanguage());

export const setLanguage = (code: string) => {
  try {
    localStorage.setItem(languageKey, code);
  } catch {
    // storage unavailable: the choice lives for this page only
  }

  // the choice of the visitor replaces the one of the link
  const url = new URL(window.location.href);
  if (url.searchParams.has("lang")) {
    url.searchParams.delete("lang");
    window.history.replaceState(window.history.state, "", url);
  }

  return loadLanguage(code);
};

// Without a text these show the message of the server.
const optionalKeys = ["error_too_many_requests"];

for (const [code, { texts }] of Object.entries(ui.translations ?? {})) {
  for (const key of Object.keys(texts ?? {})) {
    if (!(key in en) && !optionalKeys.includes(key)) {
      console.warn(`turna login: unknown text key "${key}" for language "${code}"`);
    }
  }
}

export const t = derived(
  active,
  ({ texts }) =>
    (key: keyof typeof en, vars: Record<string, string | number> = {}) =>
      texts[key].replace(/\{(\w+)\}/g, (match, name) => (name in vars ? String(vars[name]) : match)),
);

/** Text for a message produced outside the page, or the message itself. */
export const message = (key: string, fallback: string) => get(active).texts[key] ?? fallback;
