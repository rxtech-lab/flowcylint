// Load the project's compiler but do not execute the files under inspection.
const fs = require("node:fs")
let ts
try {
    ts = require("typescript")
} catch {
    console.error("Install TypeScript in this package to inspect TypeScript or JavaScript boundaries")
    process.exit(1)
}
const files = JSON.parse(fs.readFileSync(0, "utf8"))
const facts = {parameters: [], coverage: []}
const config = ts.findConfigFile(".", ts.sys.fileExists, "tsconfig.json") ||
    ts.findConfigFile(".", ts.sys.fileExists, "jsconfig.json")
let options = {}
if (config) {
    const parsed = ts.getParsedCommandLineOfConfigFile(config, {}, {
        ...ts.sys, onUnRecoverableConfigFileDiagnostic: err => {throw new Error(err.messageText)}
    })
    const invalid = parsed.errors.find(e => e.code !== 18003)
    if (invalid) throw new Error(invalid.messageText)
    options = parsed.options
}
const program = ts.createProgram(files, {...options, allowJs:true, checkJs:true, noEmit:true})
const checker = program.getTypeChecker()

function identify(type) {
    // The compiler also represents boolean and literal choices as unions.
    // Only accept a composite type if every constituent is independently safe.
    if (type.isUnionOrIntersection()) {
        if (type.types.some(part => identify(part)))
            return {issue:"A concrete or structural type could not be verified"}
        return
    }
    if (type.flags & (ts.TypeFlags.Any | ts.TypeFlags.Unknown | ts.TypeFlags.TypeParameter))
        return {issue:"A concrete or structural type could not be verified"}
    if (!type.isClass()) return
    const symbol = type.getSymbol()
    const declarations = symbol?.declarations || []
    if (declarations.some(d => ts.getCombinedModifierFlags(d) & ts.ModifierFlags.Abstract)) return
    const behavior = checker.getPropertiesOfType(type).some(prop =>
        prop.declarations?.some(d => ts.isMethodDeclaration(d)))
    if (behavior) return {concrete:symbol.name}
}
for (const path of files) {
    const file = program.getSourceFile(path)
    const error = file && program.getSyntacticDiagnostics(file)[0]
    if (!file || error) {
        facts.coverage.push({path, status:"unresolved", message:error ? ts.flattenDiagnosticMessageText(error.messageText, " ") : "Cannot read source"})
        continue
    }
    const pos = off => file.getLineAndCharacterOfPosition(off)
    function visit(fn) {
        if ((ts.isFunctionDeclaration(fn) || ts.isMethodDeclaration(fn)) && fn.name && fn.body) {
            for (const param of fn.parameters) {
                const result = identify(checker.getTypeAtLocation(param))
                if (!result) continue
                const item = param.type || param
                facts.parameters.push({...result, path, function:fn.name.getText(file), parameter:param.name.getText(file),
                    range:{start:pos(item.getStart(file)),end:pos(item.getEnd())}})
            }
        }
        ts.forEachChild(fn,visit)
    }
    visit(file)
    facts.coverage.push({path,status:"verified",message:"TypeScript compiler inspected parameter types"})
}
process.stdout.write(JSON.stringify(facts))
