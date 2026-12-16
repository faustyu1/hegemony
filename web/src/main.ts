import "@fontsource-variable/golos-text";
import "@fontsource-variable/literata";
import { createApp, defineAsyncComponent } from "vue";
import App from "./App.vue";
import "./style.css";

const root = document.documentElement.hasAttribute("data-operator")
  ? defineAsyncComponent(() => import("./OperatorView.vue"))
  : App;
createApp(root).mount("#app");

// Ask the Mini App host to expand. Plain browsers retain their usual viewport.
if (new URLSearchParams(location.hash.slice(1)).has("tgWebAppData")) {
  const host = window as Window & {
    TelegramWebviewProxy?: { postEvent: (type: string, data: string) => void };
  };
  for (const eventType of ["web_app_ready", "web_app_expand", "web_app_request_fullscreen"]) {
    if (host.TelegramWebviewProxy) host.TelegramWebviewProxy.postEvent(eventType, "{}");
    else if (window.parent !== window)
      window.parent.postMessage(
        JSON.stringify({ eventType, eventData: {} }),
        "https://web.telegram.org",
      );
  }
}
