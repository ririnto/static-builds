import type { ESTree, Scope, SourceCode } from "@oxlint/plugins";

const frameworks = new Set(["vitest", "@jest/globals", "bun:test"]);
const common = ["describe", "test", "it", "beforeEach", "afterEach"];
const nodeRegistrations = new Set([...common, "suite", "before", "after"]);
const registrations = new Set([...common, "beforeAll", "afterAll"]);
const modifiers = ["only", "skip", "todo"];
const nodeModifiers = new Set([...modifiers, "expectFailure"]);
const runnerModifiers = new Set([
  ...modifiers,
  "concurrent",
  "sequential",
  "each"
]);

const isWrapper = (node: ESTree.Node) =>
  node.type === "ChainExpression" ||
  node.type === "ParenthesizedExpression" ||
  node.type === "TSAsExpression" ||
  node.type === "TSInstantiationExpression" ||
  node.type === "TSNonNullExpression" ||
  node.type === "TSSatisfiesExpression" ||
  node.type === "TSTypeAssertion";

const unwrap = (node: ESTree.Expression) => {
  let current = node;
  while (isWrapper(current)) {
    current = current.expression;
  }
  return current;
};

const memberName = (member: ESTree.MemberExpression) => {
  if (!member.computed) {
    return member.property.type === "Identifier" ? member.property.name : null;
  }
  const key = unwrap(member.property);
  if (key.type === "Literal" && typeof key.value === "string") {
    return key.value;
  }
  if (key.type === "TemplateLiteral" && key.expressions.length === 0) {
    return key.quasis[0].value.cooked;
  }
  return null;
};

const callTarget = (node: ESTree.Expression) => {
  let call = unwrap(node);
  while (
    call.type === "AwaitExpression" ||
    (call.type === "UnaryExpression" && call.operator === "void")
  ) {
    call = unwrap(call.argument);
  }
  if (call.type !== "CallExpression") {
    return null;
  }
  let callee = unwrap(call.callee);
  const methods: string[] = [];
  while (
    callee.type === "MemberExpression" ||
    callee.type === "CallExpression" ||
    callee.type === "TaggedTemplateExpression"
  ) {
    const applied = callee.type !== "MemberExpression";
    if (callee.type === "CallExpression") {
      callee = unwrap(callee.callee);
    } else if (callee.type === "TaggedTemplateExpression") {
      callee = unwrap(callee.tag);
    }
    if (callee.type !== "MemberExpression") {
      return null;
    }
    const method = memberName(callee);
    if (method === null || applied !== (method === "each")) {
      return null;
    }
    methods.push(method);
    callee = unwrap(callee.object);
  }
  return callee.type === "Identifier" ? { callee, methods } : null;
};

const runnerImport = (
  callee: ESTree.IdentifierReference,
  sourceCode: SourceCode
) => {
  let scope: Scope | null = sourceCode.getScope(callee);
  while (scope && !scope.set.has(callee.name)) {
    scope = scope.upper;
  }
  const definitions = scope?.set.get(callee.name)?.defs;
  const binding = definitions?.length === 1 ? definitions[0] : undefined;
  if (
    binding?.type !== "ImportBinding" ||
    binding.parent?.type !== "ImportDeclaration" ||
    binding.parent.importKind === "type"
  ) {
    return null;
  }
  const runner = binding.parent.source.value;
  const specifier = binding.node;
  if (specifier.type === "ImportNamespaceSpecifier") {
    return { runner, name: null };
  }
  if (specifier.type === "ImportDefaultSpecifier") {
    return { runner, name: "default" };
  }
  if (specifier.type === "ImportSpecifier" && specifier.importKind !== "type") {
    const { imported } = specifier;
    return {
      runner,
      name: imported.type === "Identifier" ? imported.name : imported.value
    };
  }
  return null;
};

const registration = (node: ESTree.Expression, sourceCode: SourceCode) => {
  const target = callTarget(node);
  if (!target) {
    return null;
  }
  const binding = runnerImport(target.callee, sourceCode);
  if (!binding) {
    return null;
  }
  const { methods } = target;
  const { runner } = binding;
  let name = binding.name ?? methods.pop();
  if (runner === "node:test") {
    if (name === "default") {
      name = nodeRegistrations.has(methods.at(-1) ?? "")
        ? methods.pop()
        : "test";
    }
    if (
      name !== undefined &&
      nodeRegistrations.has(name) &&
      methods.every((method) => nodeModifiers.has(method))
    ) {
      return name;
    }
  } else if (
    frameworks.has(runner) &&
    name !== undefined &&
    (registrations.has(name) || (runner === "vitest" && name === "suite")) &&
    methods.every((method) => runnerModifiers.has(method))
  ) {
    return name;
  }
  return null;
};

/**
 * Visit adjacent registrations at module scope and directly inside suite callbacks.
 */
export const forEachSibling = (
  node: ESTree.Program | ESTree.BlockStatement,
  sourceCode: SourceCode,
  visit: (
    previous: ESTree.ExpressionStatement,
    next: ESTree.ExpressionStatement
  ) => void
) => {
  if (node.type === "BlockStatement") {
    let callback = node.parent;
    if (
      callback.type !== "ArrowFunctionExpression" &&
      callback.type !== "FunctionExpression"
    ) {
      return;
    }
    while (isWrapper(callback.parent)) {
      callback = callback.parent;
    }
    const call = callback.parent;
    if (call?.type !== "CallExpression" || !call.arguments.includes(callback)) {
      return;
    }
    const suite = registration(call, sourceCode);
    if (suite !== "describe" && suite !== "suite") {
      return;
    }
  }
  let previous: ESTree.ExpressionStatement | undefined;
  for (const statement of node.body) {
    if (
      statement.type === "ExpressionStatement" &&
      registration(statement.expression, sourceCode) !== null
    ) {
      if (previous) {
        visit(previous, statement);
      }
      previous = statement;
    } else {
      previous = undefined;
    }
  }
};
