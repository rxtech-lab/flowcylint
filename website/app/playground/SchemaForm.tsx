"use client";

import { useState, type ReactNode } from "react";
import { ChevronRight, Plus, X } from "lucide-react";
import type { Rule } from "../../lib/registry";
import "./schema.css";

type Dictionary = Record<string, unknown>;
type Change = (value: unknown) => void;
type FieldProps = {
  root: Dictionary;
  schema: Dictionary;
  label: string;
  value: unknown;
  change: Change;
  depth: number;
  required?: boolean;
};

function object(value: unknown): value is Dictionary {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

// Resolve the rule's own JSON pointers only. The WASM host validates the full schema.
function resolve(root: Dictionary, raw: unknown): Dictionary {
  if (!object(raw)) return {};
  let schema = raw;
  for (let i = 0; i < 8 && typeof schema.$ref === "string"; i++) {
    if (!schema.$ref.startsWith("#/")) return {};
    let target: unknown = root;
    for (const part of schema.$ref.slice(2).split("/")) {
      const name = part.replaceAll("~1", "/").replaceAll("~0", "~");
      if (!object(target) || !Object.hasOwn(target, name)) return {};
      target = target[name];
    }
    if (!object(target)) return {};
    const { $ref, ...siblings } = schema;
    schema = { ...target, ...siblings };
  }
  return schema;
}

function title(name: string, schema: Dictionary) {
  if (typeof schema.title === "string" && schema.title) return schema.title;
  if (name === "typescript") return "TypeScript";
  if (name === "javascript") return "JavaScript";
  const words = name.replace(/([a-z])([A-Z])/g, "$1 $2").replace(/[_-]+/g, " ");
  return words.charAt(0).toUpperCase() + words.slice(1).toLowerCase();
}

function groupOrder(schema: Dictionary) {
  if (schema.type === "number" || schema.type === "integer") return 0;
  if (schema.type === "object" || schema.type === "array") return 2;
  return 1;
}

function Group({ label, count, children }: { label: string; count: number; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return <details onToggle={event => setOpen(event.currentTarget.open)}>
    <summary><ChevronRight size={14} />{label}<small>{count}</small></summary>
    {open && <div className="schema-group">{children}</div>}
  </details>;
}

function Remove({ label, remove }: { label: string; remove: () => void }) {
  return <button className="icon" type="button" aria-label={"Remove " + label} onClick={remove}>
    <X size={14} />
  </button>;
}

function seed(schema: Dictionary) {
  if (schema.default !== undefined) return schema.default;
  if (Array.isArray(schema.enum) && schema.enum.length) return schema.enum[0];
  switch (schema.type) {
    case "object": return {};
    case "array": return [];
    case "boolean": return false;
    case "integer": case "number": return typeof schema.minimum === "number" ? schema.minimum : 0;
    default: return "";
  }
}

function Properties({ root, schema, value, change, depth, label }: FieldProps) {
  const [key, setKey] = useState("");
  const data = object(value) ? value : {};
  const properties = object(schema.properties) ? schema.properties : {};
  const fields = Object.entries(properties).map(([name, raw]) => ({
    name, spec: resolve(root, raw),
    required: Array.isArray(schema.required) && schema.required.includes(name),
  }));
  fields.sort((a, b) => Number(b.required) - Number(a.required) || groupOrder(a.spec) - groupOrder(b.spec));
  const extra = object(schema.additionalProperties) ? resolve(root, schema.additionalProperties) : null;
  function set(name: string, next: unknown) {
    const updated = { ...data, [name]: next };
    if (next === undefined) delete updated[name];
    change(updated);
  }
  return <>
    {fields.map(({ name, spec, required }) => <Field key={name} label={title(name, spec)} root={root} schema={spec}
      depth={depth + 1} required={required} value={Object.hasOwn(data, name) ? data[name] : undefined}
      change={next => set(name, next)} />)}
    {extra && <>
      {Object.keys(data).filter(name => !Object.hasOwn(properties, name)).map(name =>
        <div className="schema-item" key={name}>
          <Field label={name} schema={extra} root={root} depth={depth + 1} value={data[name]}
            change={next => set(name, next)} />
          <Remove label={name} remove={() => set(name, undefined)} />
        </div>)}
      <div className="schema-item">
        <input aria-label={"New key for " + label} placeholder="New key" value={key} onChange={e => setKey(e.target.value)} />
        <button className="link" type="button" disabled={!key || Object.hasOwn(data, key) || Object.hasOwn(properties, key)}
          onClick={() => { set(key, seed(extra)); setKey(""); }}><Plus size={14} />Add</button>
      </div>
    </>}
    {!fields.length && !extra && <p>Configure {label} in the JSON editor.</p>}
  </>;
}

function Field(props: FieldProps) {
  const { root, schema, label, change, depth, required } = props;
  // PrepareFS merges only top-level defaults. Keep the JSON draft sparse.
  const fallback = depth === 1 ? schema.default : undefined;
  const value = props.value === undefined ? fallback : props.value;
  const [cleared, setCleared] = useState(false);
  if (depth > 6) return <p>Edit {label} in JSON.</p>;
  const choices = schema.enum;
  if (Array.isArray(choices) && choices.length && choices.every(v => ["string", "number", "boolean"].includes(typeof v))) {
    const selected = choices.indexOf(props.value);
    const invalid = props.value !== undefined && selected < 0;
    const canOmit = !required || fallback !== undefined;
    return <label>{label}
      <select required={required} aria-invalid={invalid} value={invalid ? "invalid" : selected < 0 ? "" : selected}
        onChange={e => change(e.target.value === "" ? undefined : choices[Number(e.target.value)])}>
        {invalid && <option value="invalid" disabled>Invalid ({JSON.stringify(props.value)})</option>}
        <option value="" disabled={!canOmit}>
          {fallback !== undefined ? "Default (" + String(fallback) + ")" : canOmit ? "Default" : "Choose…"}
        </option>
        {choices.map((choice, i) => <option key={i} value={i}>{String(choice)}</option>)}
      </select>
    </label>;
  }
  switch (schema.type) {
    case "number": case "integer":
      return <label>{label}
        <input type="number" required={required} step={schema.type === "integer" ? 1 : "any"}
          min={typeof schema.minimum === "number" ? schema.minimum : undefined}
          max={typeof schema.maximum === "number" ? schema.maximum : undefined}
          value={cleared || typeof value !== "number" ? "" : value}
          onBlur={() => setCleared(false)}
          onChange={e => {
            const next = e.target.valueAsNumber;
            setCleared(!Number.isFinite(next));
            change(Number.isFinite(next) ? next : undefined);
          }} />
      </label>;
    case "boolean":
      return <label>{label}<input type="checkbox" checked={value === true} onChange={e => change(e.target.checked)} /></label>;
    case "string":
      return <label className="schema-text">{label}
        <input type="text" required={required} value={typeof value === "string" ? value : ""} onChange={e => change(e.target.value)} />
      </label>;
    case "array": {
      if (!object(schema.items)) break;
      const rows = Array.isArray(value) ? value : [];
      const item = resolve(root, schema.items);
      return <Group label={label} count={rows.length}>
        {rows.map((row, i) => <div className="schema-item" key={i}>
          {item.type === "string" && !item.enum
            ? <input aria-label={label + " " + (i + 1)} value={typeof row === "string" ? row : ""}
              onChange={e => change(rows.with(i, e.target.value))} />
            : <Field label={"Item " + (i + 1)} root={root} schema={item} depth={depth + 1} value={row}
              required change={next => { if (next !== undefined) change(rows.with(i, next)); }} />}
          <Remove label={label + " " + (i + 1)} remove={() => change(rows.filter((_, j) => i !== j))} />
        </div>)}
        <button className="link" type="button" onClick={() => change([...rows, seed(item)])}>
          <Plus size={14} />Add item
        </button>
      </Group>;
    }
    case "object":
      return <Group label={label} count={object(value) ? Object.keys(value).length : 0}>
        <Properties {...props} value={value} />
      </Group>;
  }
  return <p>Edit {label} in JSON.</p>;
}

export default function SchemaForm({ rule, value, onChange, disabled }: {
  rule: Rule; value: string; onChange: (json: string) => void; disabled: boolean;
}) {
  let parsed: unknown;
  try { parsed = JSON.parse(value); } catch { /* Preserve the draft while the user edits JSON. */ }
  return <fieldset className="schema-form" aria-label="Rule settings" disabled={disabled} key={rule.id}>
    {object(parsed)
      ? <Properties label={rule.id} root={rule.schema} schema={rule.schema} depth={0} value={parsed}
        change={next => onChange(JSON.stringify(next, null, 2))} />
      : <p>Enter a valid JSON object to use the form.</p>}
  </fieldset>;
}
