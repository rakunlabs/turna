import { getSettingValue } from "./state/settings.svelte";
import type { SettingNamespace } from "./api";

/** The built-in mails, shared with the server. */
const files = import.meta.glob<Record<string, string>>("../../../mails/*.json", {
  eager: true,
  import: "default",
});

const builtin = Object.fromEntries(
  Object.entries(files).map(([path, texts]) => [path.replace(/^.*\/|\.json$/g, ""), texts]),
);

const builtinLanguages = Object.keys(builtin).sort((a, b) =>
  languageName(a).localeCompare(languageName(b)),
);

export function languageName(code: string) {
  try {
    return new Intl.DisplayNames(["en"], { type: "language" }).of(code) ?? code;
  } catch {
    return code;
  }
}

// Chinese is chosen by script, not by country
const scripts: Record<string, string> = { "zh-CN": "zh-Hans", "zh-TW": "zh-Hant" };

/** A language in its own language, as its speakers look for it. */
export function nativeName(code: string) {
  try {
    const name = new Intl.DisplayNames([code], { type: "language" }).of(scripts[code] ?? code) ?? code;
    return name.charAt(0).toLocaleUpperCase(code) + name.slice(1);
  } catch {
    return code;
  }
}

/** Built-in languages and the ones translated in a settings namespace. */
export function mailLanguages(namespace: SettingNamespace) {
  const translations = getSettingValue(namespace, ["translations"]);
  const added = Object.keys(translations && typeof translations === "object" ? translations : {});

  return [...builtinLanguages, ...added.filter((code) => !(code in builtin))];
}

/** Built-in text in a language, English where it has none. */
export function standardMail(key: string, language: string) {
  return builtin[language]?.[key] ?? builtin.en[key];
}

/** Where a template is stored: at the top for the default, else per language. */
export function mailPath(language: string, field: string) {
  return language ? ["translations", language, field] : [field];
}
