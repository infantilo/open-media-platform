// Wartung → Einstellungen → IS-10: Clients des Autorisierungsservers (AMWA IS-10) verwalten. Ein Registrierungs-Token wird
// einmal angezeigt; damit meldet sich ein Client selbst an (RFC 7591).

import { t } from "./i18n.ts";
import { apiFetch } from "./connection.ts";
import { confirmDialog } from "../kit/omp-confirm.ts";
import { copyText } from "../kit/insecure-context.ts";

interface Client {
  client_id: string;
  client_name?: string;
  grant_types: string[];
  scope: string[];
  write: boolean;
}

interface Status {
  enabled: boolean;
  issuer?: string;
  scopes?: string[];
  clients?: Client[];
}

class Is10Panel extends HTMLElement {
  #st: Status | null = null;
  #error = "";
  #token = "";
  #scope = new Set<string>(["connection", "node"]);
  #write = false;

  connectedCallback() {
    this.style.cssText = "display:block;margin-bottom:28px;max-width:900px;";
    if (!this.#st) void this.#load();
  }

  async #load() {
    try {
      const res = await apiFetch("/api/v1/admin/is10");
      if (res.ok) {
        this.#st = await res.json();
        this.#error = "";
      } else this.#error = await res.text();
    } catch (e) {
      this.#error = String(e);
    }
    this.#render();
  }

  async #send(path: string, method: string, body?: unknown): Promise<Response | null> {
    const res = await apiFetch(path, {
      method,
      headers: { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!res.ok) {
      this.#error = await res.text();
      this.#render();
      return null;
    }
    return res;
  }

  async #createToken() {
    const res = await this.#send("/api/v1/admin/is10/initial-tokens", "POST", { scope: [...this.#scope], write: this.#write });
    if (!res) return;
    this.#token = String((await res.json()).token ?? "");
    this.#error = "";
    this.#render();
  }

  async #remove(c: Client) {
    if (!(await confirmDialog(t("is10.confirmDelete", { p0: c.client_name || c.client_id })))) return;
    if (await this.#send(`/api/v1/admin/is10/clients/${encodeURIComponent(c.client_id)}`, "DELETE")) await this.#load();
  }

  async #rotate() {
    if (!(await confirmDialog(t("is10.confirmRotate")))) return;
    await this.#send("/api/v1/admin/is10/rotate-key", "POST");
  }

  #el<K extends keyof HTMLElementTagNameMap>(tag: K, text = "", css = ""): HTMLElementTagNameMap[K] {
    const e = document.createElement(tag);
    if (text) e.textContent = text;
    if (css) e.style.cssText = css;
    return e;
  }

  #button(label: string, onClick: () => void): HTMLButtonElement {
    const b = this.#el("button", label, "padding:5px 12px;cursor:pointer;");
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  #render() {
    this.textContent = "";
    this.append(this.#el("h3", t("is10.title")), this.#el("p", t("is10.intro"), "color:var(--omp-text-dim);"));
    if (this.#error) this.append(this.#el("p", this.#error, "color:var(--omp-danger,#ff6b6b);"));
    const st = this.#st;
    if (!st) return;
    if (!st.enabled) {
      this.append(this.#el("p", t("is10.disabled")));
      return;
    }
    this.append(this.#el("p", t("is10.issuer", { p0: st.issuer ?? "" })));

    const table = this.#el("table", "", "width:100%;border-collapse:collapse;margin:8px 0 18px;");
    const head = table.createTHead().insertRow();
    for (const h of [t("is10.name"), t("is10.clientId"), t("is10.grants"), t("is10.scopes"), t("is10.rights"), ""]) {
      head.append(this.#el("th", h, "text-align:left;padding:4px 8px;border-bottom:1px solid var(--omp-border,#333);"));
    }
    const body = table.createTBody();
    for (const c of st.clients ?? []) {
      const row = body.insertRow();
      for (const v of [c.client_name ?? "", c.client_id, c.grant_types.join(", "), c.scope.join(", "), c.write ? t("is10.readWrite") : t("is10.readOnly")]) {
        row.append(this.#el("td", v, "padding:4px 8px;overflow-wrap:anywhere;"));
      }
      row.insertCell().append(this.#button(t("is10.delete"), () => void this.#remove(c)));
    }
    this.append(table);
    if (!st.clients?.length) this.append(this.#el("p", t("is10.noClients"), "color:var(--omp-text-dim);"));

    this.append(this.#el("h4", t("is10.newClient")), this.#el("p", t("is10.newClientHint"), "color:var(--omp-text-dim);"));
    const scopes = this.#el("div", "", "display:flex;flex-wrap:wrap;gap:12px;margin-bottom:8px;");
    const check = (label: string, on: boolean, set: (v: boolean) => void) => {
      const l = this.#el("label");
      const box = this.#el("input");
      box.type = "checkbox";
      box.checked = on;
      box.addEventListener("change", () => set(box.checked));
      l.append(box, " " + label);
      return l;
    };
    for (const s of st.scopes ?? []) {
      scopes.append(check(s, this.#scope.has(s), (v) => void (v ? this.#scope.add(s) : this.#scope.delete(s))));
    }
    this.append(scopes, check(t("is10.allowWrite"), this.#write, (v) => (this.#write = v)));
    const actions = this.#el("div", "", "display:flex;gap:8px;margin-top:10px;");
    actions.append(this.#button(t("is10.createToken"), () => void this.#createToken()), this.#button(t("is10.rotate"), () => void this.#rotate()));
    this.append(actions);

    if (this.#token) {
      const box = this.#el("div", "", "margin-top:12px;");
      box.append(
        this.#el("p", t("is10.tokenOnce")),
        this.#el("code", this.#token, "display:block;overflow-wrap:anywhere;padding:8px;border:1px solid var(--omp-border,#333);margin-bottom:8px;"),
        this.#button(t("is10.copy"), () => void copyText(this.#token)),
      );
      this.append(box);
    }
  }
}

customElements.define("omp-is10-panel", Is10Panel);
