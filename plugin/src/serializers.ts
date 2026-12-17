// Serializers — turn Figma nodes, styles, and variable values into plain
// JSON for the MCP server.
//
// Object property order matters: the plugin answers are serialized with
// JSON.stringify, which emits properties in insertion order, and the server
// side passes them straight through to clients.

export const isMixed = (value: any) => typeof value === "symbol";

// Snap float noise (123.99999999999999) back to 2-decimal pixel values.
const round2 = (v: number) => Math.round(v * 100) / 100;

// 0..1 channel → 0..255 byte, clamped.
const channelByte = (channel: number) =>
  Math.max(0, Math.min(255, Math.round(channel * 255)));

const byteHex = (byte: number) => byte.toString(16).padStart(2, "0");

export const toHex = (color: any) =>
  `#${byteHex(channelByte(color.r))}${byteHex(channelByte(color.g))}${byteHex(
    channelByte(color.b),
  )}`;

// Opacity 1 renders as plain hex; anything else gets an alpha byte appended.
const hexWithAlpha = (hex: string, opacity: any) => {
  const alpha = opacity != null ? opacity : 1;
  if (alpha === 1) return hex;
  return hex + byteHex(channelByte(alpha));
};

export const serializePaints = (paints: any) => {
  if (isMixed(paints)) return "mixed";

  if (!paints || !Array.isArray(paints)) return undefined;

  const solids: string[] = [];
  for (const paint of paints) {
    if (paint.type !== "SOLID" || !("color" in paint)) continue;
    solids.push(hexWithAlpha(toHex(paint.color), paint.opacity));
  }

  return solids.length > 0 ? solids : undefined;
};

export const getBounds = (node: any) => {
  const hasBox = "x" in node && "y" in node && "width" in node && "height" in node;
  if (!hasBox) return undefined;

  return {
    x: round2(node.x),
    y: round2(node.y),
    width: round2(node.width),
    height: round2(node.height),
  };
};

// styleName resolves a style id to its display name; non-string ids (the
// "mixed" symbol) resolve to nothing.
const styleName = async (styleId: any) => {
  if (!styleId || typeof styleId !== "string") return undefined;
  const style = await figma.getStyleByIdAsync(styleId);
  return style ? style.name : undefined;
};

export const serializeStyles = async (node: any) => {
  const styles: any = {};

  if ("fills" in node) {
    // A named style, when present, is more useful than raw paint values.
    const fillStyle = await styleName(node.fillStyleId);
    if (fillStyle) styles.fillStyle = fillStyle;
    const fills = serializePaints(node.fills);
    if (fills !== undefined) styles.fills = fills;
  }

  if ("strokes" in node) {
    const strokeStyle = await styleName(node.strokeStyleId);
    if (strokeStyle) styles.strokeStyle = strokeStyle;
    const strokes = serializePaints(node.strokes);
    if (strokes !== undefined) styles.strokes = strokes;
  }

  if ("cornerRadius" in node) {
    const cr = isMixed(node.cornerRadius) ? "mixed" : node.cornerRadius;
    if (cr !== 0) styles.cornerRadius = cr;
  }

  // Auto-layout frames carry their layout semantics (direction, spacing,
  // alignment, sizing); plain frames/groups add nothing here.
  if ("layoutMode" in node && node.layoutMode !== "NONE") {
    styles.autoLayout = {
      direction: node.layoutMode,
      gap: node.itemSpacing,
      primaryAxisAlign: node.primaryAxisAlignItems,
      counterAxisAlign: node.counterAxisAlignItems,
      primaryAxisSizing: node.primaryAxisSizingMode,
      counterAxisSizing: node.counterAxisSizingMode,
      wrap: "layoutWrap" in node ? node.layoutWrap : undefined,
      counterAxisSpacing:
        "counterAxisSpacing" in node ? node.counterAxisSpacing : undefined,
    };
  }

  if ("paddingLeft" in node) {
    styles.padding = {
      top: node.paddingTop,
      right: node.paddingRight,
      bottom: node.paddingBottom,
      left: node.paddingLeft,
    };
  }

  return styles;
};

// mixedOr renders a possibly-symbol property as "mixed" or its raw value.
const mixedOr = (value: any) => (isMixed(value) ? "mixed" : value);

export const serializeLineHeight = (lineHeight: any) => {
  if (isMixed(lineHeight)) return "mixed";

  if (!lineHeight || lineHeight.unit === "AUTO") return undefined;

  return { value: lineHeight.value, unit: lineHeight.unit };
};

export const serializeLetterSpacing = (letterSpacing: any) => {
  if (isMixed(letterSpacing)) return "mixed";

  if (!letterSpacing || letterSpacing.value === 0) return undefined;

  return { value: letterSpacing.value, unit: letterSpacing.unit };
};

export const serializeText = async (node: any, base: any) => {
  let fontFamily: any;
  let fontStyle: any;

  if (typeof node.fontName === "symbol") {
    fontFamily = "mixed";
    fontStyle = "mixed";
  } else if (node.fontName) {
    fontFamily = node.fontName.family;
    fontStyle = node.fontName.style;
  }

  const textStyle = await styleName(node.textStyleId);

  // Assign in the wire order; keys must not be reordered.
  const styles: any = Object.assign({}, base.styles);
  if (textStyle) styles.textStyle = textStyle;
  styles.fontSize = mixedOr(node.fontSize);
  styles.fontFamily = fontFamily;
  styles.fontStyle = fontStyle;
  styles.fontWeight = mixedOr(node.fontWeight);
  styles.textDecoration = isMixed(node.textDecoration)
    ? "mixed"
    : node.textDecoration !== "NONE"
      ? node.textDecoration
      : undefined;
  styles.lineHeight = serializeLineHeight(node.lineHeight);
  styles.letterSpacing = serializeLetterSpacing(node.letterSpacing);
  styles.textAlignHorizontal = mixedOr(node.textAlignHorizontal);
  styles.textAlignVertical = mixedOr(node.textAlignVertical);

  return Object.assign({}, base, { characters: node.characters, styles });
};

export const serializeNode = async (node: any): Promise<any> => {
  const base = {
    id: node.id,
    name: node.name,
    type: node.type,
    bounds: getBounds(node),
    styles: await serializeStyles(node),
  };

  if (node.type === "TEXT") return serializeText(node, base);

  if (!("children" in node)) return base;

  // Hidden layers stay out of the tree — they are invisible to the design
  // and only confuse consumers.
  const visibleChildren = node.children.filter(
    (child: any) => child.visible !== false,
  );
  const children = await Promise.all(visibleChildren.map(serializeNode));
  return Object.assign({}, base, { children });
};

// deduplicateStyles shrinks a serialized tree by hoisting fill/stroke arrays
// that appear on more than one node into globalVars.styles under short keys
// ("s1", "s2", …). Nodes then reference the key instead of repeating the
// array. Trees without repetition come back untouched, globalVars undefined.
export const deduplicateStyles = (tree: any): { tree: any; globalVars: Record<string, any> | undefined } => {
  // Pass 1: tally how often each serialized array occurs.
  const tallies = new Map<string, number>();
  const tally = (node: any) => {
    if (!node || typeof node !== "object") return;
    const styles = node.styles;
    if (styles) {
      for (const kind of ["fills", "strokes"]) {
        if (!Array.isArray(styles[kind])) continue;
        const key = JSON.stringify(styles[kind]);
        tallies.set(key, (tallies.get(key) ?? 0) + 1);
      }
    }
    if (Array.isArray(node.children)) node.children.forEach(tally);
  };
  tally(tree);

  // Shared values earn a ref key, numbered in first-seen order.
  const refByKey = new Map<string, string>();
  const pool: Record<string, any> = {};
  let serial = 0;
  for (const [key, times] of tallies) {
    if (times < 2) continue;
    const ref = `s${++serial}`;
    refByKey.set(key, ref);
    pool[ref] = JSON.parse(key);
  }
  if (refByKey.size === 0) return { tree, globalVars: undefined };

  // Pass 2: swap repeated arrays for their ref keys.
  const rewrite = (node: any): any => {
    if (!node || typeof node !== "object") return node;

    let current = node;
    const styles = node.styles;
    if (styles) {
      let updated = styles;
      for (const kind of ["fills", "strokes"]) {
        if (!Array.isArray(styles[kind])) continue;
        const ref = refByKey.get(JSON.stringify(styles[kind]));
        if (ref) updated = { ...updated, [kind]: ref };
      }
      if (updated !== styles) current = { ...node, styles: updated };
    }

    if (Array.isArray(node.children)) {
      current = { ...current, children: node.children.map(rewrite) };
    }
    return current;
  };

  return { tree: rewrite(tree), globalVars: { styles: pool } };
};

// serializeVariableValue reduces a variable's raw value to its wire shape:
// aliases keep only their id, colors become {type, r, g, b, a}, everything
// else passes through as-is.
const isRGB = (v: any) => "r" in v && "g" in v && "b" in v;

export const serializeVariableValue = (value: any) => {
  if (value === null || typeof value !== "object") return value;

  if (value.type === "VARIABLE_ALIAS") {
    return { type: "VARIABLE_ALIAS", id: value.id };
  }

  if (isRGB(value)) {
    const alpha = "a" in value ? value.a : 1;
    return { type: "COLOR", r: value.r, g: value.g, b: value.b, a: alpha };
  }

  return value;
};
