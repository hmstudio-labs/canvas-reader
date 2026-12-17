import { serializeNode, getBounds, serializeStyles, isMixed, deduplicateStyles } from "./serializers";

// ── get_design_context machinery ─────────────────────────────────────────────
//
// Options shared by every walker invocation.
interface WalkOptions {
  depth: number;
  detail: "minimal" | "compact" | "full";
  dedupe: boolean;
  componentDefs: Map<string, any>;
}

// summarize renders a node at reduced verbosity: minimal keeps only
// id/name/type/bounds, compact adds styles and non-default opacity.
// (Hidden nodes never reach here — their parents filter them out before
// descending; "full" detail is routed to fullWalk instead.)
const summarize = async (node: any, detail: string) => {
  const base = { id: node.id, name: node.name, type: node.type, bounds: getBounds(node) };
  if (detail === "minimal") return base;

  const styles = await serializeStyles(node);
  const result: any = Object.assign({}, base);
  if (Object.keys(styles).length > 0) result.styles = styles;
  if ("opacity" in node && node.opacity !== 1) result.opacity = node.opacity;
  return result;
};

// instanceOverrides diffs an instance subtree against its main component
// and reports only what differs: text content, swapped nested component
// mains, and property changes (visible/opacity/fills).
const instanceOverrides = async (
  instanceNode: any,
  componentNode: any,
): Promise<{ id: string; name: string; type: string; characters?: string; mainComponentId?: string | null; visible?: boolean; opacity?: number; fills?: any }[]> => {
  const overrides: any[] = [];
  if (!instanceNode?.children || !componentNode?.children) return overrides;

  for (let i = 0; i < instanceNode.children.length; i++) {
    const instChild = instanceNode.children[i];
    const compChild = componentNode.children[i];
    if (!instChild || !compChild) continue;

    const propChanges: any = {};
    if ("visible" in instChild && "visible" in compChild && instChild.visible !== compChild.visible) {
      propChanges.visible = instChild.visible;
    }
    if ("opacity" in instChild && "opacity" in compChild && instChild.opacity !== compChild.opacity) {
      propChanges.opacity = instChild.opacity;
    }
    if ("fills" in instChild && "fills" in compChild && !isMixed(instChild.fills) && !isMixed(compChild.fills)) {
      if (JSON.stringify(instChild.fills) !== JSON.stringify(compChild.fills)) {
        propChanges.fills = instChild.fills;
      }
    }
    const hasPropChanges = Object.keys(propChanges).length > 0;

    if (instChild.type === "TEXT") {
      const entry: any = { id: instChild.id, name: instChild.name, type: "TEXT" };
      let changed = false;
      if (instChild.characters !== compChild.characters) {
        entry.characters = instChild.characters;
        changed = true;
      }
      if (hasPropChanges) {
        Object.assign(entry, propChanges);
        changed = true;
      }
      if (changed) overrides.push(entry);
      continue;
    }

    if (instChild.type === "INSTANCE") {
      const [instMain, compMain] = await Promise.all([
        instChild.getMainComponentAsync(),
        compChild.type === "INSTANCE" ? compChild.getMainComponentAsync() : Promise.resolve(null),
      ]);
      const swapped = instMain?.id !== compMain?.id;
      if (swapped || hasPropChanges) {
        const entry: any = {
          id: instChild.id,
          name: instChild.name,
          type: "INSTANCE",
          mainComponentId: instMain?.id ?? null,
        };
        if (hasPropChanges) Object.assign(entry, propChanges);
        overrides.push(entry);
      }
      if (!swapped && instMain) {
        overrides.push(...(await instanceOverrides(instChild, instMain)));
      }
      continue;
    }

    if (hasPropChanges) {
      overrides.push({ id: instChild.id, name: instChild.name, type: instChild.type, ...propChanges });
    }
    if ("children" in instChild) {
      overrides.push(...(await instanceOverrides(instChild, compChild)));
    }
  }
  return overrides;
};

// instanceRef collapses an INSTANCE node into a reference entry: which
// component it points at, its property values, and the override diff. The
// component definition itself is registered once in componentDefs.
const instanceRef = async (node: any, componentDefs: Map<string, any>) => {
  const mainComponent = await node.getMainComponentAsync();
  if (mainComponent && !componentDefs.has(mainComponent.id)) {
    componentDefs.set(mainComponent.id, await serializeNode(mainComponent));
  }

  const props: Record<string, any> = {};
  if (node.componentProperties) {
    for (const [key, prop] of Object.entries(node.componentProperties)) {
      props[key] = (prop as any).value;
    }
  }

  const result: any = {
    id: node.id,
    name: node.name,
    type: node.type,
    bounds: getBounds(node),
    mainComponentId: mainComponent?.id ?? null,
  };
  if (Object.keys(props).length > 0) result.componentProperties = props;

  const overrides = await instanceOverrides(node, mainComponent);
  if (overrides.length > 0) result.overrides = overrides;
  return result;
};

// fullWalk serializes with serializeNode and stops descending once `level`
// reaches depth, replacing the remaining children with a count. Hidden
// children are excluded everywhere (serializeNode already drops them; the
// count matches what a reader would actually see).
const fullWalk = async (node: any, level: number, opts: WalkOptions) => {
  const serialized = await serializeNode(node);
  if (!serialized.children) return serialized;

  if (level >= opts.depth) {
    const visibleCount = node.children
      ? node.children.filter((c: any) => c.visible !== false).length
      : 0;
    return Object.assign({}, serialized, {
      children: undefined,
      childCount: visibleCount,
    });
  }

  const childNodes = await Promise.all(
    serialized.children.map((child: any) => figma.getNodeByIdAsync(child.id)),
  );
  const children = await Promise.all(
    childNodes
      .filter((n: any) => n !== null && n.type !== "DOCUMENT")
      .map((n: any) => walkWithLimit(n, level + 1, opts)),
  );
  return Object.assign({}, serialized, { children });
};

// summarizedWalk is the compact/minimal path: summarize this level, then
// either report childCount (depth exhausted) or descend. Hidden children
// are pruned along the way.
const summarizedWalk = async (node: any, level: number, opts: WalkOptions) => {
  const serialized = await summarize(node, opts.detail);
  const visibleChildren =
    "children" in node
      ? node.children.filter((c: any) => c.visible !== false)
      : [];
  if (visibleChildren.length === 0) return serialized;

  if (level >= opts.depth) {
    return Object.assign({}, serialized, { childCount: visibleChildren.length });
  }

  const children = await Promise.all(
    visibleChildren
      .filter((n: any) => n.type !== "DOCUMENT")
      .map((n: any) => walkWithLimit(n, level + 1, opts)),
  );
  return Object.assign({}, serialized, { children });
};

// walkWithLimit renders one node (and, budget permitting, its subtree) for
// get_design_context. Instances are collapsed when dedupe is on.
const walkWithLimit = async (node: any, level: number, opts: WalkOptions): Promise<any> => {
  if (opts.dedupe && node.type === "INSTANCE") {
    return instanceRef(node, opts.componentDefs);
  }
  if (opts.detail === "full") {
    return fullWalk(node, level, opts);
  }
  return summarizedWalk(node, level, opts);
};

// ── request dispatch ─────────────────────────────────────────────────────────

export const handleReadDocumentRequest = async (request: any) => {
  switch (request.type) {
    case "get_document": {
      const raw = await serializeNode(figma.currentPage);
      const { tree, globalVars } = deduplicateStyles(raw);
      return {
        type: request.type,
        requestId: request.requestId,
        data: globalVars ? { ...tree, globalVars } : tree,
      };
    }

    case "get_selection":
      return {
        type: request.type,
        requestId: request.requestId,
        data: await Promise.all(figma.currentPage.selection.map((node) => serializeNode(node))),
      };

    case "get_node": {
      const nodeId = request.nodeIds && request.nodeIds[0];
      if (!nodeId) throw new Error("nodeIds is required for get_node");
      const node = await figma.getNodeByIdAsync(nodeId);
      if (!node || node.type === "DOCUMENT")
        throw new Error(`Node not found: ${nodeId}`);
      return {
        type: request.type,
        requestId: request.requestId,
        data: await serializeNode(node),
      };
    }

    case "get_nodes_info": {
      if (!request.nodeIds || request.nodeIds.length === 0)
        throw new Error("nodeIds is required for get_nodes_info");
      const nodes = await Promise.all(
        request.nodeIds.map((id: string) => figma.getNodeByIdAsync(id)),
      );
      return {
        type: request.type,
        requestId: request.requestId,
        data: await Promise.all(
          nodes
            .filter((n) => n !== null && n.type !== "DOCUMENT")
            .map((n) => serializeNode(n)),
        ),
      };
    }

    case "get_design_context": {
      const opts: WalkOptions = {
        depth:
          request.params && request.params.depth != null
            ? request.params.depth
            : 2,
        detail: (request.params && request.params.detail) || "full",
        dedupe: !!(request.params && request.params.dedupeComponents),
        componentDefs: new Map<string, any>(),
      };

      const selection = figma.currentPage.selection;
      const contextNodes =
        selection.length > 0
          ? await Promise.all(
              selection.map((node) => walkWithLimit(node, 0, opts)),
            )
          : [await walkWithLimit(figma.currentPage, 0, opts)];

      const { tree: dedupedNodes, globalVars } = deduplicateStyles({ children: contextNodes });
      const data: any = {
        fileName: figma.root.name,
        currentPage: {
          id: figma.currentPage.id,
          name: figma.currentPage.name,
        },
        selectionCount: selection.length,
        context: (dedupedNodes as any).children,
      };
      if (opts.componentDefs.size > 0) data.componentDefs = Object.fromEntries(opts.componentDefs);
      if (globalVars) data.globalVars = globalVars;
      return {
        type: request.type,
        requestId: request.requestId,
        data,
      };
    }

    case "get_metadata":
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          fileName: figma.root.name,
          currentPageId: figma.currentPage.id,
          currentPageName: figma.currentPage.name,
          pageCount: figma.root.children.length,
          pages: figma.root.children.map((page) => ({
            id: page.id,
            name: page.name,
          })),
        },
      };

    case "get_pages":
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          currentPageId: figma.currentPage.id,
          pages: figma.root.children.map((page) => ({
            id: page.id,
            name: page.name,
          })),
        },
      };

    case "get_viewport":
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          center: { x: figma.viewport.center.x, y: figma.viewport.center.y },
          zoom: figma.viewport.zoom,
          bounds: {
            x: figma.viewport.bounds.x,
            y: figma.viewport.bounds.y,
            width: figma.viewport.bounds.width,
            height: figma.viewport.bounds.height,
          },
        },
      };

    case "get_fonts": {
      const fontMap = new Map<string, any>();
      const collectFonts = (n: any) => {
        if (n.type === "TEXT") {
          const fontName = n.fontName;
          if (typeof fontName !== "symbol" && fontName) {
            const key = `${fontName.family}::${fontName.style}`;
            if (!fontMap.has(key)) {
              fontMap.set(key, { family: fontName.family, style: fontName.style, nodeCount: 0 });
            }
            fontMap.get(key).nodeCount++;
          }
        }
        if ("children" in n) n.children.forEach(collectFonts);
      };
      collectFonts(figma.currentPage);
      const fonts = Array.from(fontMap.values()).sort((a, b) => b.nodeCount - a.nodeCount);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: fonts.length, fonts },
      };
    }

    case "search_nodes": {
      const query = request.params && request.params.query
        ? request.params.query.toLowerCase()
        : "";
      const scopeNodeId = request.params && request.params.nodeId;
      const types = request.params && request.params.types ? request.params.types : [];
      const limit = request.params && request.params.limit ? request.params.limit : 50;
      const root = scopeNodeId
        ? await figma.getNodeByIdAsync(scopeNodeId)
        : figma.currentPage;
      if (!root) throw new Error(`Node not found: ${scopeNodeId}`);
      const results: any[] = [];
      const search = async (n: any) => {
        if (results.length >= limit) return;
        if ("visible" in n && !n.visible) return; // hidden layers (and their subtree) are out of scope
        if (n !== root) {
          const nameMatch = !query || n.name.toLowerCase().includes(query);
          const typeMatch = types.length === 0 || types.includes(n.type);
          if (nameMatch && typeMatch) {
            results.push({
              id: n.id,
              name: n.name,
              type: n.type,
              bounds: getBounds(n),
            });
          }
        }
        if (results.length < limit && "children" in n) {
          for (const child of n.children) await search(child);
        }
      };
      await search(root);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: results.length, nodes: results },
      };
    }

    case "get_reactions": {
      const nodeId = request.nodeIds && request.nodeIds[0];
      if (!nodeId) throw new Error("nodeId is required for get_reactions");
      const node = await figma.getNodeByIdAsync(nodeId);
      if (!node || node.type === "DOCUMENT") throw new Error(`Node not found: ${nodeId}`);
      const reactions = "reactions" in node ? node.reactions : [];
      return {
        type: request.type,
        requestId: request.requestId,
        data: { nodeId: node.id, name: node.name, reactions },
      };
    }

    case "scan_text_nodes": {
      const nodeId = request.params && request.params.nodeId;
      if (!nodeId) throw new Error("nodeId is required for scan_text_nodes");
      const root = await figma.getNodeByIdAsync(nodeId);
      if (!root) throw new Error(`Node not found: ${nodeId}`);
      const textNodes: any[] = [];
      const findText = async (n: any) => {
        if ("visible" in n && !n.visible) return; // skip hidden layers and their subtree
        if (n.type === "TEXT") {
          textNodes.push({
            id: n.id,
            name: n.name,
            characters: n.characters,
            fontSize: isMixed(n.fontSize) ? "mixed" : n.fontSize,
            fontName: isMixed(n.fontName) ? "mixed" : n.fontName,
          });
        }
        if ("children" in n)
          for (const child of n.children) await findText(child);
      };
      figma.ui.postMessage({
        type: "progress_update",
        requestId: request.requestId,
        progress: 10,
        message: "Scanning text nodes...",
      });
      await new Promise((r) => setTimeout(r, 0));
      await findText(root);
      return {
        type: request.type,
        requestId: request.requestId,
        data: { count: textNodes.length, textNodes },
      };
    }

    case "scan_nodes_by_types": {
      const nodeId = request.params && request.params.nodeId;
      const types =
        request.params && request.params.types ? request.params.types : [];
      if (!nodeId)
        throw new Error("nodeId is required for scan_nodes_by_types");
      if (types.length === 0)
        throw new Error("types must be a non-empty array");
      const root = await figma.getNodeByIdAsync(nodeId);
      if (!root) throw new Error(`Node not found: ${nodeId}`);
      const matchingNodes: any[] = [];
      const findByTypes = async (n: any) => {
        if ("visible" in n && !n.visible) return;
        if (types.includes(n.type)) {
          matchingNodes.push({
            id: n.id,
            name: n.name,
            type: n.type,
            bbox: {
              x: "x" in n ? n.x : 0,
              y: "y" in n ? n.y : 0,
              width: "width" in n ? n.width : 0,
              height: "height" in n ? n.height : 0,
            },
          });
        }
        if ("children" in n)
          for (const child of n.children) await findByTypes(child);
      };
      figma.ui.postMessage({
        type: "progress_update",
        requestId: request.requestId,
        progress: 10,
        message: `Scanning for types: ${types.join(", ")}...`,
      });
      await new Promise((r) => setTimeout(r, 0));
      await findByTypes(root);
      return {
        type: request.type,
        requestId: request.requestId,
        data: {
          count: matchingNodes.length,
          matchingNodes,
          searchedTypes: types,
        },
      };
    }

    default:
      return null;
  }
};
