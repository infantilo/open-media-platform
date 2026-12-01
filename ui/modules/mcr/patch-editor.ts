// Patch-Editor einer Leitung (Kap. 113.4): weitere Quellen, Kreuzschiene über alle Quellen, Versatz je Ausgang.
import { t } from "../host.ts";
import { field, h, input, note, select } from "./mcr-dom.ts";
import { KINDS, type Kind } from "./mcr-logic.ts";
import { addOutput, addSource, fromNormalize, isRouted, type Patch, type PatchSource, removeOutput, removeSource, setChannels, setOffset, straight, swap, toggle, toNormalize, updateSource, videoWaitFrames } from "./patch-logic.ts";

/** Felder zur Verbindung einer Quelle (aus dem Leitungsformular, um keinen Ringimport zu bauen). */
export interface ConnectionFields { el: HTMLElement; read: () => Record<string, unknown> | null }
export type ConnectionFactory = (kind: "existing" | Kind, transport: Record<string, unknown>) => ConnectionFields;

export function patchEditor(nz: Record<string, unknown>, houseChannels: number, frameMs: number, connection: ConnectionFactory): { el: HTMLElement; read: () => Record<string, unknown> } {
  let p: Patch = fromNormalize(nz, houseChannels);
  const root = h("div", { class: "mcr-form mcr-patch" });
  const kindOf = (s: PatchSource): "" | "existing" | Kind => (!s.transport ? "" : s.transport.existing ? "existing" : (s.kind as Kind) ?? "");
  // Verbindungsfelder je Quelle behalten ihren Inhalt über Neuaufbauten hinweg.
  const conns = new Map<string, { kind: string; f: ConnectionFields }>();
  const connFor = (s: PatchSource, kind: "existing" | Kind) => {
    let c = conns.get(s.id);
    if (!c || c.kind !== kind) {
      const tr = (s.transport ?? {}) as Record<string, unknown>;
      c = { kind, f: connection(kind, kind === "existing" ? ((tr.existing ?? {}) as Record<string, unknown>) : tr) };
      conns.set(s.id, c);
    }
    return c.f;
  };
  const chosen = new Map<string, "" | "existing" | Kind>(p.sources.map((s) => [s.id, kindOf(s)]));
  let error = "";
  const apply = (next: Patch | null, fail = "") => {
    if (next) p = next;
    error = next ? "" : fail;
    render();
  };
  const small = (text: string, title: string, fn: () => void) => {
    const b = h("button", { type: "button", class: "mcr-btn mcr-btn-sm", title }, text);
    b.addEventListener("click", fn);
    return b;
  };
  const number = (value: number | undefined, change: (v: number) => void, title: string) => {
    const i = input(value ?? 0, { type: "number", step: "any", title, class: "mcr-patch-num" });
    i.addEventListener("change", () => change(Number(i.value)));
    return i;
  };

  const sourceBox = (s: PatchSource) => {
    const name = input(s.name);
    name.addEventListener("change", () => apply(updateSource(p, s.id, { name: name.value }), t("mcr.patch.nameTaken")));
    const kind = chosen.get(s.id) ?? "";
    const kindSel = select([{ value: "", label: t("mcr.patch.placeholder") }, { value: "existing", label: t("mcr.src.existing") }, ...KINDS.filter((k) => k !== "mxl").map((k) => ({ value: k as string, label: t(`mcr.kind.${k}`) }))], kind);
    kindSel.addEventListener("change", () => {
      chosen.set(s.id, kindSel.value as "" | "existing" | Kind);
      render();
    });
    const head = h("div", { class: "mcr-form-grid" }, field(t("mcr.patch.name"), name), field(t("mcr.patch.connection"), kindSel),
      field(t("mcr.patch.base"), number(s.baseOffsetMs, (v) => apply(updateSource(p, s.id, { baseOffsetMs: v })), t("mcr.patch.baseHint"))));
    return h("div", { class: "mcr-fieldset" }, head, kind ? connFor(s, kind).el : note(t("mcr.patch.placeholderHint")), small(t("mcr.patch.removeSource"), "", () => apply(removeSource(p, s.id))));
  };

  const grid = () => {
    const head1 = h("tr", {}, h("th", {}));
    const head2 = h("tr", {}, h("th", {}, t("mcr.patch.inputs")));
    for (const o of p.outputs) {
      const straightSel = select([{ value: "", label: "1:1 …" }, ...p.inputs.map((i) => ({ value: i.id, label: i.name }))], "", { title: t("mcr.patch.straight") });
      straightSel.addEventListener("change", () => straightSel.value && apply(straight(p, o.id, straightSel.value)));
      head1.append(h("th", { colspan: String(o.channels.length), class: "mcr-patch-out" }, h("b", {}, o.name),
        h("label", {}, t("mcr.patch.offset"), number(o.offsetMs, (v) => apply(setOffset(p, o.id, v)), t("mcr.patch.offsetHint"))),
        h("label", {}, t("mcr.patch.channels"), number(o.channels.length, (v) => apply(setChannels(p, "outputs", o.id, v)), "")),
        h("span", {}, straightSel, small("⇄", t("mcr.patch.swap"), () => apply(swap(p, o.id))), small("✕", t("mcr.patch.removeOutput"), () => apply(removeOutput(p, o.id))))));
      o.channels.forEach((_, i) => head2.append(h("th", {}, String(i + 1))));
    }
    const body = h("tbody", {});
    p.inputs.forEach((inp, n) => {
      body.append(h("tr", { class: "mcr-patch-group" }, h("th", { colspan: String(1 + p.outputs.reduce((a, o) => a + o.channels.length, 0)) },
        h("b", {}, n === 0 ? `${inp.name} (${t("mcr.patch.main")})` : inp.name), h("label", {}, t("mcr.patch.channels"), number(inp.channels.length, (v) => apply(setChannels(p, "inputs", inp.id, v)), "")))));
      inp.channels.forEach((_, c) => {
        const row = h("tr", {}, h("th", {}, `${inp.name} ${c + 1}`));
        for (const o of p.outputs) {
          o.channels.forEach((_, k) => {
            const on = isRouted(p, o.id, k + 1, inp.id, c + 1);
            const b = h("button", { type: "button", class: "mcr-patch-x", "aria-pressed": String(on), "aria-label": `${inp.name} ${c + 1} → ${o.name} ${k + 1}` }, on ? "●" : "");
            b.addEventListener("click", () => apply(toggle(p, o.id, k + 1, inp.id, c + 1)));
            row.append(h("td", {}, b));
          });
        }
        body.append(row);
      });
    });
    return h("div", { class: "mcr-patch-scroll" }, h("table", { class: "mcr-patch-grid" }, h("thead", {}, head1, head2), body));
  };

  const render = () => {
    const scroll = root.querySelector(".mcr-patch-scroll");
    const at = [scroll?.scrollLeft ?? 0, scroll?.scrollTop ?? 0];
    const newSource = input("", { placeholder: t("mcr.patch.newSource") });
    const newOutput = input("", { placeholder: t("mcr.patch.newOutput") });
    const video = select([{ value: "", label: t("mcr.patch.main") }, ...p.sources.map((s) => ({ value: s.id, label: s.name }))], p.videoSource);
    video.addEventListener("change", () => apply({ ...p, videoSource: video.value }));
    const wait = videoWaitFrames(p, frameMs);
    root.replaceChildren(
      note(t("mcr.patch.hint")),
      ...p.sources.map(sourceBox),
      h("div", { class: "mcr-quick" }, newSource, small(t("mcr.patch.addSource"), "", () => apply(addSource(p, newSource.value), t("mcr.patch.nameTaken")))),
      h("div", { class: "mcr-form-grid" }, field(t("mcr.patch.video"), video)),
      grid(),
      h("div", { class: "mcr-quick" }, newOutput, small(t("mcr.patch.addOutput"), "", () => apply(addOutput(p, newOutput.value), t("mcr.patch.nameTaken")))),
      h("div", { class: "mcr-hint", role: "status" }, wait > 0 ? t("mcr.patch.videoWaits", { n: wait }) : t("mcr.patch.videoOnTime")),
      ...(error ? [h("div", { class: "mcr-hint", role: "alert" }, error)] : []),
    );
    const next = root.querySelector(".mcr-patch-scroll");
    if (next) [next.scrollLeft, next.scrollTop] = at;
  };
  render();

  return {
    el: root,
    read: () => {
      const sources = p.sources.map((s) => {
        const kind = chosen.get(s.id) ?? "";
        const { transport: _old, kind: _k, ...rest } = s;
        if (!kind) return rest as PatchSource;
        const tr = connFor(s, kind).read();
        if (!tr) throw new Error(t("mcr.patch.sourceMissing", { name: s.name }));
        return { ...rest, ...(kind === "existing" ? { kind: "mxl", transport: { existing: tr } } : { kind, transport: tr }) } as PatchSource;
      });
      return toNormalize({ ...p, sources }, nz);
    },
  };
}
