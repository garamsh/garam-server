// @vitest-environment node
// Every path the web asks the platform for is one the contract has. The
// mock server of the other tests answers whatever a handler names, so a
// path wrong in both passes them.
import path from "node:path";

import ts from "typescript";
import { describe, expect, it } from "vitest";

const ROOT = path.resolve(__dirname, "../../..");

/** The calls whose first argument is a path under `/v1`. */
const CALLS = new Set([
  "garamFetch",
  "garamFetchAuthenticated",
  "garamFetchEveryPage",
  "garamRequest",
]);

/** A part of a path known only when the call is made. */
const UNKNOWN = "{}";

const config = ts.parseJsonConfigFileContent(
  ts.readConfigFile(path.join(ROOT, "tsconfig.json"), ts.sys.readFile).config,
  ts.sys,
  ROOT,
);
const program = ts.createProgram(config.fileNames, config.options);
const checker = program.getTypeChecker();
const sources = program
  .getSourceFiles()
  .filter(
    (file) =>
      file.fileName.startsWith(`${ROOT}/src/`) &&
      !/__tests__|\/testing\/|\.test\.tsx?$/.test(file.fileName),
  );

const nodes: ts.Node[] = [];
function collect(node: ts.Node) {
  nodes.push(node);
  ts.forEachChild(node, collect);
}
sources.forEach(collect);
const calls = nodes.filter(ts.isCallExpression);

/** What each parameter and binding stands for in one reading. */
type Bound = ReadonlyMap<ts.Node, Value>;
type Value = { expression: ts.Expression; bound: Bound };

function declarationOf(name: ts.Node): ts.Declaration | undefined {
  let symbol =
    ts.isIdentifier(name) && ts.isShorthandPropertyAssignment(name.parent)
      ? checker.getShorthandAssignmentValueSymbol(name.parent)
      : checker.getSymbolAtLocation(name);
  if (symbol && symbol.flags & ts.SymbolFlags.Alias) {
    symbol = checker.getAliasedSymbol(symbol);
  }
  return symbol?.valueDeclaration;
}

function functionOf(
  node: ts.Declaration | undefined,
): ts.FunctionLikeDeclaration | undefined {
  if (!node) return undefined;
  if (ts.isFunctionDeclaration(node)) return node;
  if (ts.isVariableDeclaration(node) && node.initializer) {
    const value = node.initializer;
    if (ts.isArrowFunction(value) || ts.isFunctionExpression(value)) {
      return value;
    }
  }
  return undefined;
}

function returned(of: ts.FunctionLikeDeclaration): ts.Expression[] {
  if (!of.body) return [];
  if (!ts.isBlock(of.body)) return [of.body];
  const found: ts.Expression[] = [];
  const walk = (node: ts.Node) => {
    if (ts.isReturnStatement(node) && node.expression) {
      found.push(node.expression);
    }
    if (!ts.isFunctionLike(node)) ts.forEachChild(node, walk);
  };
  ts.forEachChild(of.body, walk);
  return found;
}

/** The values a parameter takes at the calls of its function. */
function passed(parameter: ts.ParameterDeclaration): ts.Expression[] {
  const owner = parameter.parent;
  const index = owner.parameters.indexOf(parameter);
  return calls
    .filter((call) => functionOf(declarationOf(call.expression)) === owner)
    .flatMap((call) => call.arguments.slice(index, index + 1));
}

/** The values written to a typed property, in every object of its type. */
function assigned(property: ts.Declaration): ts.Expression[] {
  return nodes.flatMap((node) => {
    const written = ts.isPropertyAssignment(node)
      ? node.initializer
      : ts.isShorthandPropertyAssignment(node)
        ? node.name
        : undefined;
    if (!written) return [];
    const holder = node.parent as ts.ObjectLiteralExpression;
    const declared = checker
      .getContextualType(holder)
      ?.getProperty(
        (node as ts.PropertyAssignment).name.getText(),
      )?.declarations;
    return declared?.includes(property) ? [written] : [];
  });
}

const join = (left: string[], right: string[]) =>
  left.flatMap((start) => right.map((end) => start + end));

/** Every string an expression may be, `{}` where only a run knows. */
function read(node: ts.Expression, bound: Bound, depth = 0): string[] {
  const next = (expression: ts.Expression, with_ = bound) =>
    read(expression, with_, depth + 1);
  if (depth > 12) return [UNKNOWN];
  if (ts.isStringLiteralLike(node)) return [node.text];
  if (
    ts.isParenthesizedExpression(node) ||
    ts.isAsExpression(node) ||
    ts.isNonNullExpression(node)
  ) {
    return next(node.expression);
  }
  if (ts.isTemplateExpression(node)) {
    return node.templateSpans.reduce(
      (all, span) =>
        join(join(all, next(span.expression)), [span.literal.text]),
      [node.head.text],
    );
  }
  if (ts.isConditionalExpression(node)) {
    return [...next(node.whenTrue), ...next(node.whenFalse)];
  }
  if (ts.isBinaryExpression(node)) {
    const operator = node.operatorToken.kind;
    if (operator === ts.SyntaxKind.PlusToken) {
      return join(next(node.left), next(node.right));
    }
    if (operator === ts.SyntaxKind.AmpersandAmpersandToken) {
      const left = next(node.left);
      if (left.every((one) => one === "")) return [""];
      if (left.every((one) => one !== "" && !one.includes(UNKNOWN))) {
        return next(node.right);
      }
      return ["", ...next(node.right)];
    }
    return [...next(node.left), ...next(node.right)];
  }
  if (ts.isCallExpression(node)) {
    const declared = declarationOf(node.expression);
    // A function handed in is read at each caller that hands one in.
    const functions =
      declared && ts.isParameter(declared)
        ? passed(declared).filter(ts.isArrowFunction)
        : [functionOf(declared)].filter((one) => one !== undefined);
    const values = functions.flatMap((called) => {
      const inner = new Map(bound);
      called.parameters.forEach((parameter, index) => {
        const argument = node.arguments[index] ?? parameter.initializer;
        if (argument) {
          inner.set(parameter, { expression: argument, bound });
        }
      });
      return returned(called).flatMap((value) => next(value, inner));
    });
    return values.length > 0 ? values : [UNKNOWN];
  }
  if (ts.isPropertyAccessExpression(node)) {
    const declared = declarationOf(node.name);
    if (!declared) return [UNKNOWN];
    if (ts.isPropertyAssignment(declared)) return next(declared.initializer);
    const found = assigned(declared).flatMap((value) => next(value));
    return found.length > 0 ? found : [UNKNOWN];
  }
  if (ts.isIdentifier(node)) {
    const declared = declarationOf(node);
    if (!declared) return [UNKNOWN];
    const value = bound.get(declared);
    if (value) return next(value.expression, value.bound);
    if (ts.isVariableDeclaration(declared) && declared.initializer) {
      return next(declared.initializer);
    }
    if (ts.isParameter(declared)) {
      const found = passed(declared).flatMap((argument) => next(argument));
      if (found.length > 0) return found;
    }
  }
  return [UNKNOWN];
}

/** The paths the web asks, each with the place that asks it. */
function asked(): { at: string; path: string }[] {
  return calls.flatMap((call) => {
    const name = call.expression.getText();
    const [first] = call.arguments;
    if (!first) return [];
    const file = call.getSourceFile();
    const at = `${path.relative(ROOT, file.fileName)}:${
      file.getLineAndCharacterOfPosition(call.getStart()).line + 1
    }`;
    // A browser asks through the console's own `/api`.
    const browser = name === "fetch" && /^[`"']\/api\/v1/.test(first.getText());
    if (!CALLS.has(name) && !browser) return [];
    return [...new Set(read(first, new Map()))].map((one) => ({
      at,
      path: (browser ? one.replace(/^\/api\/v1/, "") : one).split(/[?&]/)[0],
    }));
  });
}

/** The contract's paths, as the SDK generated from it lists them. */
function contract(): string[][] {
  const sdk = program
    .getSourceFiles()
    .find((file) => /platform-sdk-ts\/src\/api\.ts$/.test(file.fileName));
  const paths = sdk?.statements
    .filter(ts.isInterfaceDeclaration)
    .find((one) => one.name.text === "paths");
  return (paths?.members ?? []).flatMap((member) =>
    member.name && ts.isStringLiteral(member.name)
      ? [member.name.text.replace(/^\/v1/, "").split("/")]
      : [],
  );
}

describe("the paths the web asks the platform for", () => {
  const known = contract();
  const has = (one: string) => {
    const parts = one.split("/");
    return known.some(
      (path) =>
        path.length === parts.length &&
        path.every((part, i) =>
          part.startsWith("{") ? parts[i] !== "" : part === parts[i],
        ),
    );
  };

  // The checker types the whole program on its first questions, which
  // takes a slow runner longer than a test is given by default.
  it("are all in the contract", { timeout: 60_000 }, () => {
    const all = asked();
    // Guards the reading itself: one that finds nothing passes anything.
    expect(known.length).toBeGreaterThan(200);
    expect(all.length).toBeGreaterThan(300);

    expect(all.filter((one) => !has(one.path))).toEqual([]);
  });

  it("is told from one the contract lacks", () => {
    expect(has("/me/chat-cards")).toBe(true);
    expect(has("/me/chat/cards")).toBe(false);
  });
});
