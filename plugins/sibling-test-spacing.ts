import type { ESTree, Plugin } from "@oxlint/plugins";

import { forEachSibling } from "./test-registrations.ts";

/**
 * Require one blank line between adjacent test registrations.
 */
export default {
  meta: { name: "style" },
  rules: {
    "sibling-test-spacing": {
      create(context) {
        const { sourceCode } = context;
        const inspect = (node: ESTree.Program | ESTree.BlockStatement) => {
          forEachSibling(node, sourceCode, (previous, next) => {
            if (
              next.loc.start.line - previous.loc.end.line !== 2 &&
              !sourceCode.commentsExistBetween(previous, next)
            ) {
              context.report({ messageId: "siblingSpacing", node: next });
            }
          });
        };
        return { BlockStatement: inspect, Program: inspect };
      },
      meta: {
        docs: {
          description:
            "Require one blank line between proven sibling test registrations."
        },
        messages: {
          siblingSpacing:
            "Separate sibling tests and lifecycle registrations with one blank line."
        },
        type: "problem"
      }
    }
  }
} satisfies Plugin;
