import Foundation
import SwiftParser
import SwiftSyntax

struct Position: Encodable { let line, character: Int }
struct Span: Encodable { let start, end: Position }
struct Site: Encodable { let path, module: String; let range: Span }
struct Reference: Encodable { let name: String; let site: Site }
struct Read: Encodable {
    let model: Reference
    let property: String
    let site: Site
    let conditional: Site?
}

struct Scope: Encodable {
    var writes = [Reference]()
    var opaque: Site?
    var modifier: Site?

    // The walker descends a modifier chain from the outside in. Opaque
    // modifiers may replace inherited values, but a closer injection wins.
    mutating func unknownModifier(at site: Site) {
        modifier = site
        writes.removeAll()
    }
}
struct Edge: Encodable { let view: Reference; let scope: Scope }
struct View: Encodable { let declaration: Reference; let reads: [Read]; let edges: [Edge] }
struct Root: Encodable { let name: String; let site: Site; let edges: [Edge] }
struct Problem: Encodable { let message: String; let site: Site }
struct Graph: Encodable {
    let version = 1
    var models = [Reference]()
    var views = [View]()
    var roots = [Root]()
    var issues = [Problem]()
}

struct Source {
    let path, module: String
    let tree: SourceFileSyntax
    let locations: SourceLocationConverter
    let lines: [Substring]

    init(path: String, module: String) throws {
        self.path = path
        self.module = module
        let text = try String(contentsOfFile: path, encoding: .utf8)
        tree = Parser.parse(source: text)
        locations = SourceLocationConverter(fileName: path, tree: tree)
        lines = text.split(omittingEmptySubsequences: false, whereSeparator: \.isNewline)
    }
    func position(_ offset: AbsolutePosition) -> Position {
        let point = locations.location(for: offset)
        let line = point.line - 1
        guard lines.indices.contains(line) else { return Position(line: line, character: 0) }
        let bytes = lines[line].utf8.prefix(point.column - 1)
        return Position(line: line, character: String(decoding: bytes, as: UTF8.self).utf16.count)
    }
    func site(_ node: some SyntaxProtocol) -> Site {
        Site(path: path, module: module, range: Span(
            start: position(node.positionAfterSkippingLeadingTrivia),
            end: position(node.endPositionBeforeTrailingTrivia)))
    }
    func reference(_ token: TokenSyntax, in expression: ExprSyntax? = nil) -> Reference {
        // A qualified reference can name another module even when the current
        // target declares a type with exactly the same final identifier.
        if let expression, expression.is(MemberAccessExprSyntax.self) {
            return Reference(name: expression.trimmedDescription, site: site(token))
        }
        return Reference(name: token.text, site: site(token))
    }
}

extension AttributeListSyntax {
    func attribute(_ name: String) -> AttributeSyntax? {
        compactMap { $0.as(AttributeSyntax.self) }.first {
            $0.attributeName.lastToken(viewMode: .sourceAccurate)?.text == name
        }
    }
}
