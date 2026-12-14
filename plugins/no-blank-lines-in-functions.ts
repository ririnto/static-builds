import type { ESTree, Plugin, Span } from "@oxlint/plugins";

import { forEachSibling } from "./test-registrations.ts";

/**
 * Disallow physical blank lines inside function bodies.
 */
export default {
  meta: { name: "style" },
  rules: {
    "no-blank-lines-in-functions": {
      create(context) {
        const { sourceCode } = context;
        let outerBody: ESTree.BlockStatement | undefined;
        const allowed = new Set<number>();
        const allowGap = (previous: Span, next: Span) => {
          for (
            let line = previous.loc.end.line + 1;
            line < next.loc.start.line;
            line += 1
          ) {
            allowed.add(line);
          }
        };
        return {
          BlockStatement(body) {
            const { parent } = body;
            if (
              parent.type !== "FunctionDeclaration" &&
              parent.type !== "FunctionExpression" &&
              parent.type !== "ArrowFunctionExpression"
            ) {
              return;
            }
            outerBody ??= body;
            const first = body.body.findIndex(
              (statement) =>
                statement.type !== "ExpressionStatement" ||
                typeof statement.directive !== "string"
            );
            if (first > 0) {
              allowGap(body.body[first - 1], body.body[first]);
            }
            forEachSibling(body, sourceCode, allowGap);
          },
          "BlockStatement:exit"(body) {
            if (body !== outerBody) {
              return;
            }
            let end = body.loc.start.line;
            for (const token of sourceCode.getTokens(body, {
              includeComments: true
            })) {
              for (let line = end + 1; line < token.loc.start.line; line += 1) {
                if (!allowed.has(line)) {
                  context.report({
                    loc: { start: { column: 0, line } },
                    messageId: "noBlankLines"
                  });
                }
              }
              end = token.loc.end.line;
            }
            allowed.clear();
            outerBody = undefined;
          }
        };
      },
      meta: {
        docs: {
          description: "Disallow physical blank lines inside function bodies."
        },
        messages: {
          noBlankLines: "Remove blank lines from function bodies."
        },
        type: "problem"
      }
    }
  }
} satisfies Plugin;
