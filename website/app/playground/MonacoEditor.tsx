import { useEffectEvent, useLayoutEffect, useRef } from "react";
import { editor, MarkerSeverity, Range, Uri } from "monaco-editor/editor";
import "monaco-editor/features/register.all";
import "monaco-editor/basic-languages/monaco.contribution";
import "monaco-editor/languages/features/json/register";

export type EditorMarker = {
  ruleId: string;
  message: string;
  startLine?: number;
  startColumn?: number;
  endLine?: number;
  endColumn?: number;
  severity?: "error" | "warning";
};

globalThis.MonacoEnvironment = {
  getWorker(_, label) {
    return label === "json"
      ? new Worker(new URL("./json.worker.ts", import.meta.url), { type: "module" })
      : new Worker(new URL("./editor.worker.ts", import.meta.url), { type: "module" });
  },
};

editor.defineTheme("flowcy", {
  base: "vs", inherit: true,
  colors: {
    "editor.foreground": "#23304a",
    "editorCursor.foreground": "#096be4",
    "editorLineNumber.foreground": "#8a95a9",
    "editorLineNumber.activeForeground": "#096be4",
    "editor.lineHighlightBackground": "#f4f8ff",
    "editor.selectionBackground": "#cce3ff",
  },
  rules: [
    { token: "keyword", foreground: "7543ca" },
    { token: "string", foreground: "00816b" },
    { token: "string.key.json", foreground: "0962bf" },
    { token: "number", foreground: "b34d14" },
    { token: "comment", foreground: "69758a" },
  ],
});

type Props = {
  path: string;
  value: string;
  onChange: (value: string) => void;
  readOnly: boolean;
  line?: { number: number };
  label?: string;
  markers?: EditorMarker[];
};

function resolvedMonoFont() {
  const geist = getComputedStyle(document.documentElement).getPropertyValue("--font-geist-mono").trim();
  return (geist ? geist + ", " : "") + "ui-monospace, Menlo, Consolas, monospace";
}

function clamp(n: number, min: number, max: number) {
  return Math.max(min, Math.min(max, n));
}

function resolveRange(model: editor.ITextModel, marker: EditorMarker) {
  const lineCount = Math.max(1, model.getLineCount());
  const startLineNumber = clamp(marker.startLine ?? 1, 1, lineCount);
  const endLineNumber = clamp(marker.endLine ?? startLineNumber, startLineNumber, lineCount);
  const startMax = model.getLineMaxColumn(startLineNumber);
  const endMax = model.getLineMaxColumn(endLineNumber);

  const hasSpan = typeof marker.startColumn === "number"
    && typeof marker.endColumn === "number"
    && (endLineNumber > startLineNumber || marker.endColumn > marker.startColumn);

  if (hasSpan) {
    return {
      startLineNumber,
      startColumn: clamp(marker.startColumn!, 1, startMax),
      endLineNumber,
      endColumn: clamp(marker.endColumn!, 1, endMax),
    };
  }

  const first = model.getLineFirstNonWhitespaceColumn(startLineNumber);
  const last = model.getLineLastNonWhitespaceColumn(endLineNumber);
  return {
    startLineNumber,
    startColumn: first > 0 ? first : 1,
    endLineNumber,
    endColumn: last > 0 ? last : endMax,
  };
}

export default function MonacoEditor({ path, value, onChange, readOnly, line, label, markers }: Props) {
  const host = useRef<HTMLDivElement>(null);
  const instance = useRef<editor.IStandaloneCodeEditor>(null);
  const decorations = useRef<editor.IEditorDecorationsCollection | null>(null);
  const currentText = useEffectEvent(() => value);
  const edited = useEffectEvent((text: string) => {
    if (text !== value) onChange(text);
  });

  useLayoutEffect(() => {
    const view = editor.create(host.current!, {
      model: null, theme: "flowcy", automaticLayout: true,
      readOnly, ariaLabel: label ?? path,
      accessibilitySupport: "on", editContext: false,
      autoClosingBrackets: "never", autoClosingQuotes: "never", autoSurround: "never",
      minimap: { enabled: false }, folding: false, stickyScroll: { enabled: false },
      scrollBeyondLastLine: false, overviewRulerLanes: 0, hideCursorInOverviewRuler: true,
      scrollbar: { alwaysConsumeMouseWheel: false, verticalScrollbarSize: 8 },
      wordWrap: "on", lineNumbersMinChars: 3, lineDecorationsWidth: 12,
      padding: { top: 14, bottom: 14 }, renderLineHighlightOnlyWhenFocus: true,
      fixedOverflowWidgets: true, hover: { above: false },
      fontFamily: resolvedMonoFont(),
      fontSize: matchMedia("(pointer: coarse)").matches ? 16 : 14,
      lineHeight: 23, tabSize: 2,
    });
    instance.current = view;
    decorations.current = view.createDecorationsCollection();
    let disposed = false;
    document.fonts?.ready.then(() => {
      if (!disposed) editor.remeasureFonts();
    });
    return () => {
      disposed = true;
      decorations.current?.clear();
      decorations.current = null;
      view.dispose();
    };
  }, []);

  useLayoutEffect(() => {
    const view = instance.current!;
    // The URI lets Monaco infer syntax from the virtual path. Scope it to
    // this editor so a file can have the same name as a rule's options.
    const uri = Uri.from({ scheme: "inmemory", path: "/" + view.getId() + "/" + path });
    const model = editor.createModel(currentText(), undefined, uri);
    view.setModel(model);
    const subscription = model.onDidChangeContent(() => edited(model.getValue()));
    return () => {
      subscription.dispose();
      editor.setModelMarkers(model, "flowcylint", []);
      model.dispose();
    };
  }, [path]);

  useLayoutEffect(() => {
    const view = instance.current!;
    if (view.getValue() !== value) view.setValue(value);
  }, [value]);

  useLayoutEffect(() => {
    instance.current!.updateOptions({ readOnly, ariaLabel: label ?? path });
  }, [readOnly, label, path]);

  useLayoutEffect(() => {
    const view = instance.current;
    const model = view?.getModel();
    if (!view || !model) return;
    if (!markers?.length) {
      editor.setModelMarkers(model, "flowcylint", []);
      decorations.current?.clear();
      return;
    }

    const modelMarkers: editor.IMarkerData[] = [];
    const lineDecorations: editor.IModelDeltaDecoration[] = [];

    for (const marker of markers) {
      const range = resolveRange(model, marker);
      const isWarning = marker.severity === "warning";
      const lineEmpty = model.getLineFirstNonWhitespaceColumn(range.startLineNumber) === 0;
      modelMarkers.push({
        ...range,
        source: marker.ruleId,
        message: marker.message,
        severity: isWarning ? MarkerSeverity.Warning : MarkerSeverity.Error,
      });
      lineDecorations.push({
        range: new Range(range.startLineNumber, 1, range.endLineNumber, 1),
        options: {
          isWholeLine: true,
          className: isWarning ? "editor-warn-line" : "editor-error-line",
          linesDecorationsClassName: isWarning ? "editor-warn-gutter" : "editor-error-gutter",
          ...(lineEmpty ? { hoverMessage: { value: "**" + marker.ruleId + "**: " + marker.message } } : {}),
        },
      });
    }

    editor.setModelMarkers(model, "flowcylint", modelMarkers);
    decorations.current?.set(lineDecorations);
  }, [markers, path, value]);

  useLayoutEffect(() => {
    if (!line) return;
    const view = instance.current!;
    view.setPosition({ lineNumber: line.number, column: 1 });
    view.revealLineInCenterIfOutsideViewport(line.number);
    view.focus();
  }, [line, path]);

  return <div ref={host} style={{ position: "absolute", inset: 0, overflow: "hidden" }} />;
}
