# Inspect annotations only. Never import the project.
import ast
import json
import sys
import tokenize

facts = {"parameters": [], "coverage": []}
primitives = {"str", "int", "float", "complex", "bytes", "bool", "list", "tuple", "dict", "set", "object"}
functions = (ast.FunctionDef, ast.AsyncFunctionDef)


def inspect(path):
    with tokenize.open(path) as source:
        text = source.read()
    lines = text.splitlines()
    tree = ast.parse(text)
    classes = {}
    abstract_bases = set()
    modules = set()
    for node in tree.body:
        if isinstance(node, ast.ImportFrom) and not node.level and node.module in ("abc", "typing", "typing_extensions"):
            for alias in node.names:
                if alias.name in ("ABC", "Protocol"):
                    abstract_bases.add(alias.asname or alias.name)
        if isinstance(node, ast.Import):
            for alias in node.names:
                if alias.name in ("abc", "typing", "typing_extensions"):
                    modules.add(alias.asname or alias.name)
        if isinstance(node, ast.ClassDef):
            classes[node.name] = node

    def identify(annotation):
        if isinstance(annotation, ast.Constant) and isinstance(annotation.value, str):
            annotation = ast.parse(annotation.value, mode="eval").body
        if not isinstance(annotation, ast.Name):
            return {"issue": "Expected a direct, locally identifiable type annotation"}
        name = annotation.id
        cls = classes.get(name)
        if cls is None:
            if name in primitives:
                return {}
            return {"issue": "No local declaration for " + name}
        for base in cls.bases:
            if isinstance(base, ast.Subscript):
                base = base.value
            if isinstance(base, ast.Name) and base.id in abstract_bases:
                return {}
            if isinstance(base, ast.Attribute) and isinstance(base.value, ast.Name) and base.value.id in modules and base.attr in ("ABC", "Protocol"):
                return {}
        if cls.bases or cls.keywords or cls.decorator_list:
            return {"issue": "Cannot resolve inheritance or decorators of " + name}
        if any(isinstance(n, functions) and not n.name.startswith("__") for n in cls.body):
            return {"concrete": name}
        return {}

    def location(row, col):
        prefix = lines[row - 1].encode("utf-8")[:col].decode("utf-8")
        return {"line": row - 1, "character": len(prefix.encode("utf-16-le")) // 2}

    for owner in [tree] + list(classes.values()):
        for fn in owner.body:
            if not isinstance(fn, functions) or fn.name in ("__init__", "__new__"):
                continue
            args = fn.args
            for i, p in enumerate(args.posonlyargs + args.args + args.kwonlyargs):
                if i == 0 and owner is not tree and p.arg in ("self", "cls"):
                    continue
                result = identify(p.annotation)
                if result:
                    item = p.annotation or p
                    facts["parameters"].append(dict(result, path=path, function=fn.name, parameter=p.arg,
                        range={"start": location(item.lineno, item.col_offset),
                               "end": location(item.end_lineno, item.end_col_offset)}))


for path in json.load(sys.stdin):
    try:
        inspect(path)
        facts["coverage"].append(dict(path=path, status="verified", message="Python annotations inspected"))
    except (SyntaxError, OSError, ValueError, UnicodeError) as error:
        facts["coverage"].append(dict(path=path, status="unresolved", message=str(error)))
json.dump(facts, sys.stdout)
