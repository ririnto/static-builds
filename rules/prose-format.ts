import type { MicromarkToken, Rule } from "markdownlint";

const proseContainers = new Set([
  "paragraph",
  "atxHeadingText",
  "setextHeadingText",
  "tableHeader",
  "tableData"
]);
const literalInlines = new Set([
  "codeText",
  "literalAutolink",
  "autolink",
  "link",
  "image",
  "htmlText",
  "characterReference",
  "characterEscape"
]);

const maskLiteral = (
  line: string,
  literal: MicromarkToken,
  lineNumber: number
): string => {
  const start = lineNumber === literal.startLine ? literal.startColumn - 1 : 0;
  const end =
    lineNumber === literal.endLine ? literal.endColumn - 1 : line.length;
  return `${line.slice(0, start)}${"x".repeat(end - start)}${line.slice(end)}`;
};

const collectProseLines = (
  token: MicromarkToken,
  source: readonly string[]
): ReadonlyMap<number, string> => {
  const lines = new Map<number, string>();
  const inline = [...token.children];
  for (let child = inline.pop(); child !== undefined; child = inline.pop()) {
    if (child.type === "data") {
      lines.set(
        child.startLine,
        lines.get(child.startLine) ?? source[child.startLine - 1] ?? ""
      );
    } else if (literalInlines.has(child.type)) {
      for (
        let lineNumber = child.startLine;
        lineNumber <= child.endLine;
        lineNumber += 1
      ) {
        const line = lines.get(lineNumber) ?? source[lineNumber - 1] ?? "";
        lines.set(lineNumber, maskLiteral(line, child, lineNumber));
      }
    } else {
      for (const descendant of child.children) {
        inline.push(descendant);
      }
    }
  }
  return lines;
};

/**
 * Adapted from Workgraph. See prose-format.LICENSE for its license.
 */
export default {
  description: "Prose sentences must be separated by source lines",
  function: (params, onError) => {
    const pending = [...(params.parsers.micromark?.tokens ?? [])];
    for (
      let token = pending.pop();
      token !== undefined;
      token = pending.pop()
    ) {
      if (proseContainers.has(token.type)) {
        for (const [lineNumber, source] of collectProseLines(
          token,
          params.lines
        )) {
          const line = source.slice(
            lineNumber === token.startLine ? token.startColumn - 1 : 0,
            lineNumber === token.endLine ? token.endColumn - 1 : undefined
          );
          if (
            /[.!?]["')\]]*\s+(?:[A-Z][a-z]+\s+[a-z]|[A-Z][a-z]+[.!?])/u.test(
              line
            )
          ) {
            onError({
              detail: "Put each sentence on its own source line.",
              lineNumber
            });
          }
          if (
            /;\s+(?:(?:however|therefore),?\s+|(?!(?:and|or)\s+[a-z]+\s*[.!?]?$)[a-z]+\s+[a-z])/iu.test(
              line
            )
          ) {
            onError({
              detail: "Do not join prose with semicolons.",
              lineNumber
            });
          }
        }
      } else {
        for (const child of token.children) {
          pending.push(child);
        }
      }
    }
  },
  names: ["docs/prose-format"],
  parser: "micromark",
  tags: ["docs"]
} satisfies Rule;
