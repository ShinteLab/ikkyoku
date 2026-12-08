// react-icons のアイコンを、このアプリ(素の TypeScript)で使うための薄い橋渡し。
//
// react-icons が配っているのは React コンポーネントだけで、SVG 文字列を直接取り出す
// 公開 API は無い。そこで、アイコンが返す React 要素の木をここで SVG 文字列に直す。
//
// 以前は react-dom/server の renderToStaticMarkup で直していたが、それだけのために
// react-dom(出力の 4 割近い約 180KB)を抱えていたので、この小さな変換に置き換えた
// (2026-12-08。vite の 500KB 超えの警告から)。React でアプリを書くわけではないので、
// React のレンダラは要らない。react は react-icons が要素を組むのに使うだけ。
//
// react-icons(v5)のアイコンの木はこう組まれている:
//   FiX(props)        → <IconBase attr={…} {...props}>{子の要素}</IconBase>
//   IconBase(props)   → <IconContext.Consumer>{conf => <svg …/>}</IconContext.Consumer>
// どちらもフックを使わないので、関数のコンポーネントは素の関数として呼んでよく、
// Consumer は Provider を置いていないので既定値(DefaultContext)を渡して呼ぶ。
// ⚠️ この 2 つ以外(フックを使うコンポーネントなど)が来たら投げる。黙って空にしない。
//
// SVG のサイズ・色は CSS 側で決める。ここでは size / color を渡さず、react-icons の
// 既定(width/height="1em"、色は currentColor)のまま出すので、置いた要素の
// font-size と color にそのまま追従する。
import { createElement, type ReactElement, type ReactNode } from "react";
import { DefaultContext, IconContext, type IconType } from "react-icons";

// アイコンは装飾。意味はボタン側の aria-label / title が持つので、支援技術からは隠す。
export function iconMarkup(icon: IconType): string {
  return toMarkup(createElement(icon, { "aria-hidden": true, focusable: "false" }));
}

type Props = Record<string, unknown> & { children?: ReactNode };

function toMarkup(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number" || typeof node === "bigint") {
    return escape(String(node));
  }
  if (Array.isArray(node)) return node.map(toMarkup).join("");
  const el = node as ReactElement<Props>;
  const { type, props } = el;
  if (typeof type === "string") return elementMarkup(type, props);
  if (typeof type === "function") {
    return toMarkup((type as (p: Props) => ReactNode)(props));
  }
  if (type === IconContext?.Consumer) {
    return toMarkup((props.children as unknown as (c: typeof DefaultContext) => ReactNode)(DefaultContext));
  }
  throw new Error(`iconMarkup: この要素は SVG に直せない(${String(type)})`);
}

function elementMarkup(tag: string, props: Props): string {
  let attrs = "";
  for (const [key, value] of Object.entries(props)) {
    if (key === "children") continue;
    const text = attrValue(key, value);
    if (text !== null) attrs += ` ${attrName(key)}="${escape(text)}"`;
  }
  return `<${tag}${attrs}>${toMarkup(props.children)}</${tag}>`;
}

// React と同じく、値の無い属性・真偽値(aria-* と data-* 以外)・空の style は出さない。
function attrValue(key: string, value: unknown): string | null {
  if (value === null || value === undefined) return null;
  if (key === "style") return styleText(value as Record<string, unknown>);
  if (typeof value === "boolean") {
    return key.startsWith("aria-") || key.startsWith("data-") ? String(value) : null;
  }
  if (typeof value === "function" || typeof value === "symbol") return null;
  return String(value);
}

function styleText(style: Record<string, unknown>): string | null {
  const parts: string[] = [];
  for (const [k, v] of Object.entries(style ?? {})) {
    if (v === null || v === undefined || v === "" || typeof v === "boolean") continue;
    parts.push(`${kebab(k)}:${String(v).trim()}`);
  }
  return parts.length ? parts.join(";") : null;
}

// SVG の属性のうち、React の props と同じ綴り(キャメルケース)のまま出すもの。
// これ以外のキャメルケース(strokeWidth など)はケバブケースに直す。
const keepCase = new Set([
  "viewBox", "preserveAspectRatio", "gradientUnits", "gradientTransform", "patternUnits",
  "patternContentUnits", "patternTransform", "clipPathUnits", "maskUnits", "maskContentUnits",
  "spreadMethod", "stdDeviation", "baseFrequency", "numOctaves", "pathLength", "textLength",
  "lengthAdjust", "startOffset", "markerWidth", "markerHeight", "markerUnits", "refX", "refY",
  "filterUnits", "primitiveUnits", "kernelMatrix", "tableValues", "attributeName", "baseProfile",
]);

function attrName(key: string): string {
  if (key === "className") return "class";
  if (key === "xmlnsXlink") return "xmlns:xlink";
  if (key.startsWith("xlink") && key.length > 5) return `xlink:${key.slice(5).toLowerCase()}`;
  if (key.startsWith("xml") && key.length > 3 && key !== "xmlns") {
    return `xml:${key.slice(3).toLowerCase()}`;
  }
  if (keepCase.has(key)) return key;
  return kebab(key);
}

function kebab(s: string): string {
  return s.replace(/[A-Z]/g, (c) => `-${c.toLowerCase()}`);
}

function escape(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#x27;" })[c]!);
}
