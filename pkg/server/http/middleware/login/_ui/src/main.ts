import "@/style/global.scss";
import { mount } from "svelte";
import App from "@/App.svelte";
import { initLanguage } from "@/helper/ui";

initLanguage().then(() => mount(App, { target: document.body }));
