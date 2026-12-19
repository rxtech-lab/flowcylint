import SwiftSyntax

struct Inspector {
    let source: Source
    let active: Bool
    var graph = Graph()

    mutating func inspect() {
        if source.tree.hasError {
            if active { graph.issues.append(Problem(message: "Swift parse error", site: source.site(source.tree))) }
            return
        }
        for item in source.tree.statements {
            if let model = item.item.as(ClassDeclSyntax.self),
               model.attributes.attribute("Observable") != nil ||
                    model.inheritanceClause?.inheritedTypes.contains(where: { $0.type.trimmedDescription == "Observable" }) == true {
                graph.models.append(source.reference(model.name))
            }
            if let type = item.item.as(StructDeclSyntax.self) {
                let protocols = type.inheritanceClause?.inheritedTypes.compactMap {
                    $0.type.lastToken(viewMode: .sourceAccurate)?.text
                } ?? []
                if !Set(protocols).isDisjoint(with: ["View", "NSViewRepresentable", "UIViewRepresentable"]) ||
                    (active && protocols.contains("App")) {
                    inspect(type, app: protocols.contains("App"))
                }
            }
            if active, let preview = item.item.as(MacroExpansionExprSyntax.self),
               preview.macroName.text == "Preview", let body = preview.trailingClosure {
                inspectPreview(body)
            }
            if active, let preview = item.item.as(MacroExpansionDeclSyntax.self),
               preview.macroName.text == "Preview", let body = preview.trailingClosure {
                inspectPreview(body)
            }
        }
    }

    mutating func inspectPreview(_ body: ClosureExprSyntax) {
        var walker = Walker(source: source)
        walker.visit(Syntax(body))
        graph.roots.append(Root(name: "#Preview", site: source.site(body), edges: walker.edges))
    }

    mutating func inspect(_ type: StructDeclSyntax, app: Bool) {
        var walker = Walker(source: source)
        var properties = [String: Reference]()
        for member in type.memberBlock.members {
            if let function = member.decl.as(FunctionDeclSyntax.self), let body = function.body,
               function.attributes.attribute("ViewBuilder") != nil ||
                function.signature.returnClause?.type.trimmedDescription.contains("View") == true {
                walker.builder(function.name.text, body: Syntax(body))
            }
            guard let variable = member.decl.as(VariableDeclSyntax.self) else { continue }
            for binding in variable.bindings {
                let name = binding.pattern.trimmedDescription
                if let body = binding.accessorBlock,
                   name == "body" || binding.typeAnnotation?.type.trimmedDescription.contains("View") == true {
                    walker.builder(name, body: Syntax(body))
                }
                if let attr = variable.attributes.attribute("Environment"),
                   let args = attr.arguments?.as(LabeledExprListSyntax.self),
                   let expr = args.first?.expression.as(MemberAccessExprSyntax.self), expr.declName.baseName.text == "self",
                   let model = expr.base?.lastToken(viewMode: .sourceAccurate),
                   !["?", "Optional"].contains(model.text),
                   binding.typeAnnotation?.type.is(OptionalTypeSyntax.self) != true,
                   binding.typeAnnotation?.type.trimmedDescription.hasPrefix("Optional<") != true {
                    properties[name] = source.reference(model, in: expr.base)
                }
                walker.record(binding)
            }
        }
        if let body = walker.builders["body"] { walker.visit(body) }
        if app {
            graph.roots += walker.roots
            return
        }
        var reads = [Read]()
        for (name, model) in properties.sorted(by: { $0.key < $1.key }) {
            let finder = ReadFinder(name)
            finder.walk(type.memberBlock)
            if let token = finder.first {
                reads.append(Read(model: model, property: name, site: source.site(token),
                                  conditional: finder.conditional.map { source.site($0) }))
            }
        }
        graph.views.append(View(declaration: source.reference(type.name), reads: reads, edges: walker.edges))
    }
}

// Resolve bare and self-qualified references, ignoring the stored binding itself.
final class ReadFinder: SyntaxVisitor {
    let property: String
    var first: TokenSyntax?
    var conditional: Syntax?
    init(_ property: String) {
        self.property = property
        super.init(viewMode: .sourceAccurate)
    }

    override func visit(_ node: DeclReferenceExprSyntax) -> SyntaxVisitorContinueKind {
        guard first == nil || conditional != nil, node.baseName.text == property else { return .skipChildren }
        if let access = node.parent?.as(MemberAccessExprSyntax.self), access.declName == node,
           access.base?.trimmedDescription != "self" { return .skipChildren }
        let explicitSelf = node.parent?.as(MemberAccessExprSyntax.self)?.base?.trimmedDescription == "self"
        var branch: Syntax?
        var child = Syntax(node)
        while let ancestor = child.parent {
            if ancestor.is(SwitchCaseSyntax.self) || ancestor.is(IfConfigClauseSyntax.self) ||
                (ancestor.is(IfExprSyntax.self) && !child.is(ConditionElementListSyntax.self)) ||
                (ancestor.is(TernaryExprSyntax.self) && ancestor.as(TernaryExprSyntax.self)?.condition.id != child.id) {
                branch = ancestor
            }
            if !explicitSelf, let function = ancestor.as(FunctionDeclSyntax.self),
               function.signature.parameterClause.parameters.contains(where: {
                   ($0.secondName ?? $0.firstName).text == property
               }) { return .skipChildren }
            if !explicitSelf, let block = ancestor.as(CodeBlockItemListSyntax.self) {
                for item in block.prefix(while: { $0.id != child.id }) {
                    if let variable = item.item.as(VariableDeclSyntax.self),
                       variable.bindings.contains(where: { $0.pattern.trimmedDescription == property }) {
                        return .skipChildren
                    }
                }
            }
            child = ancestor
        }
        if first != nil && branch != nil { return .skipChildren }
        first = node.baseName
        conditional = branch
        return .skipChildren
    }
}
