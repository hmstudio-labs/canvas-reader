// Export helpers: screenshots of arbitrary nodes and multi-frame PDFs.

// exportSettingsFor maps a requested format (+ scale) onto Figma's export
// settings. SVG/PDF ignore the scale; anything unrecognised renders as PNG.
const exportSettingsFor = (format: string, scale: number): any => {
  switch (format) {
    case "SVG":
      return { format: "SVG" };
    case "PDF":
      return { format: "PDF" };
    case "JPG":
      return { format: "JPG", constraint: { type: "SCALE", value: scale } };
    default:
      return { format: "PNG", constraint: { type: "SCALE", value: scale } };
  }
};

// pickTargets decides what gets exported: the requested nodes when ids are
// given, otherwise the current selection. DOCUMENT/PAGE nodes are not
// exportable and are filtered out either way.
const pickTargets = async (nodeIds: string[] | undefined) => {
  if (nodeIds && nodeIds.length > 0) {
    const found = await Promise.all(
      nodeIds.map((id: string) => figma.getNodeByIdAsync(id)),
    );
    return found.filter(
      (n: any) => n !== null && n.type !== "DOCUMENT" && n.type !== "PAGE",
    );
  }
  return figma.currentPage.selection.slice();
};

// exportOne renders one node and builds the reply entry for it.
const exportOne = async (node: any, format: string, scale: number) => {
  const bytes = await node.exportAsync(exportSettingsFor(format, scale));
  return {
    nodeId: node.id,
    nodeName: node.name,
    format,
    base64: figma.base64Encode(bytes),
    width: node.width,
    height: node.height,
  };
};

export const handleReadExportRequest = async (request: any) => {
  switch (request.type) {
    case "get_screenshot": {
      const format =
        (request.params && request.params.format) || "PNG";
      const scale =
        request.params && request.params.scale != null
          ? request.params.scale
          : 2;

      const targets = await pickTargets(request.nodeIds);
      if (targets.length === 0)
        throw new Error(
          "nothing to export — provide nodeIds or select nodes in Figma first",
        );

      const exports = await Promise.all(
        targets.map((node: any) => exportOne(node, format, scale)),
      );

      return {
        type: request.type,
        requestId: request.requestId,
        data: { exports },
      };
    }

    case "export_frames_to_pdf": {
      const nodeIds: string[] = request.nodeIds ?? [];
      if (nodeIds.length === 0) {
        throw new Error("nodeIds is required and must not be empty");
      }
      const frames: any[] = [];
      for (const id of nodeIds) {
        const node = await figma.getNodeByIdAsync(id);
        if (!node || node.type === "DOCUMENT" || node.type === "PAGE") {
          throw new Error(`Node ${id} not found or is not exportable`);
        }
        const bytes = await (node as any).exportAsync({ format: "PDF" });
        const base64 = figma.base64Encode(bytes);
        frames.push({
          nodeId: node.id,
          nodeName: node.name,
          base64,
        });
      }
      return {
        type: request.type,
        requestId: request.requestId,
        data: { frames },
      };
    }

    default:
      return null;
  }
};
