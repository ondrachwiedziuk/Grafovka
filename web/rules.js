import { $, el, listen, showNav } from "./common.js";
import { navInbox } from "./messages.js";

// A small part of Markdown: headings, lists, paragraphs, **bold** and `code`.
function inline(text) {
  return text.split(/(\*\*.+?\*\*|`[^`]+`)/).map((part) => {
    if (part.startsWith("**") && part.length > 4) return el("strong", {}, part.slice(2, -2));
    if (part.startsWith("`") && part.length > 2) return el("code", {}, part.slice(1, -1));
    return part;
  });
}

function render(markdown) {
  const out = [];
  let list = null;
  for (const line of markdown.split("\n").map((l) => l.trim())) {
    const heading = line.match(/^(#{1,3}) (.*)$/);
    const item = line.match(/^(-|\d+\.) (.*)$/);
    if (item) {
      const tag = item[1] === "-" ? "ul" : "ol";
      if (list?.localName !== tag) out.push(list = el(tag));
      list.append(el("li", {}, ...inline(item[2])));
      continue;
    }
    if (line) out.push(heading ? el(`h${heading[1].length}`, {}, ...inline(heading[2])) : el("p", {}, ...inline(line)));
    list = null;
  }
  return out;
}

showNav();
const inbox = navInbox();
listen((state) => inbox.update(state));
try {
  const response = await fetch("/api/rules");
  if (!response.ok) throw new Error();
  $("#rules").replaceChildren(...render(await response.text()));
} catch {
  $("#rules").textContent = "Pravidla se nepodařilo načíst.";
}
