import Foundation
import SwiftSyntax

struct Walker {
    let source: Source
    var edges = [Edge]()
    var roots = [Root]()
    var variables = [String: Reference]()
    var builders = [String: Syntax]()
    private(set) var ambiguous = Set<String>()
    private(set) var visiting = Set<String>()

    mutating func builder(_ name: String, body: Syntax) {
        if builders.updateValue(body, forKey: name) != nil { ambiguous.insert(name) }
    }

    mutating func record(_ binding: PatternBindingSyntax) {
        let name = binding.pattern.trimmedDescription
        let call = binding.initializer?.value.as(FunctionCallExprSyntax.self)?.calledExpression
        if let type = binding.typeAnnotation?.type, let token = type.lastToken(viewMode: .sourceAccurate) {
            variables[name] = Reference(name: type.trimmedDescription, site: source.site(token))
        } else if let token = call?.lastToken(viewMode: .sourceAccurate) {
            variables[name] = source.reference(token, in: call)
        } else {
            variables[name] = nil
        }
    }

    static let scenes: Set<String> = ["Settings", "WindowGroup", "Window", "MenuBarExtra", "DocumentGroup", "ImmersiveSpace"]
    static let containers: Set<String> = [
        "Group", "VStack", "HStack", "ZStack", "List", "Form", "Section", "LazyVStack", "LazyHStack",
        "LazyVGrid", "LazyHGrid", "Grid", "GridRow", "NavigationStack", "NavigationSplitView", "NavigationLink",
        "ScrollView", "ScrollViewReader", "TabView", "Button", "Label", "ForEach", "GeometryReader",
        "Text", "Image", "TextField", "Spacer", "Divider", "Color", "EmptyView", "ProgressView"
    ]
    static let modifiers: Set<String> = [
        "frame", "padding", "border", "font", "foregroundStyle", "foregroundColor", "background",
        "navigationTitle", "overlay", "opacity", "sheet", "popover", "toolbar", "onChange", "onAppear",
        "onDisappear", "task", "id", "disabled", "tint", "animation", "transition", "containerBackground",
        "defaultSize", "windowStyle", "commands", "listStyle", "scrollContentBackground"
    ]
    // These APIs can take view values directly. Ordinary modifier and
    // layout arguments are data, e.g. .frame(width: CGFloat(180)).
    static let viewArguments: Set<String> = ["background", "overlay", "NavigationLink"]
    static let actionModifiers: Set<String> = ["onChange", "onAppear", "onDisappear", "task"]
    static let viewLabels: Set<String> = ["content", "destination", "label", "header", "footer", "detail", "sidebar"]

    mutating func visit(_ node: Syntax, _ incoming: Scope = Scope()) {
        var scope = incoming
        if node.is(IfExprSyntax.self) || node.is(SwitchExprSyntax.self) || node.is(TernaryExprSyntax.self) ||
            node.is(IfConfigDeclSyntax.self) {
            scope.opaque = source.site(node)
        }
        if let call = node.as(FunctionCallExprSyntax.self) { visit(call, scope); return }
        if let identifier = node.as(DeclReferenceExprSyntax.self), builders[identifier.baseName.text] != nil {
            if let access = identifier.parent?.as(MemberAccessExprSyntax.self),
               access.declName == identifier, access.base?.trimmedDescription != "self" { return }
            expand(identifier.baseName, scope)
            return
        }
        if let variable = node.as(VariableDeclSyntax.self) {
            for binding in variable.bindings { record(binding) }
            return
        }
        if node.is(FunctionDeclSyntax.self) { return }
        let previous = variables
        defer { if node.is(CodeBlockItemListSyntax.self) { variables = previous } }
        for child in node.children(viewMode: .sourceAccurate) { visit(child, scope) }
    }

    mutating func expand(_ token: TokenSyntax, _ incoming: Scope) {
        let name = token.text
        guard let body = builders[name], !visiting.contains(name) else { return }
        var scope = incoming
        if ambiguous.contains(name) { scope.opaque = source.site(token) }
        visiting.insert(name)
        visit(body, scope)
        visiting.remove(name)
    }

    mutating func visit(_ call: FunctionCallExprSyntax, _ incoming: Scope) {
        guard let token = call.calledExpression.lastToken(viewMode: .sourceAccurate) else { return }
        let name = token.text
        let access = call.calledExpression.as(MemberAccessExprSyntax.self)
        var scope = incoming
        if Self.scenes.contains(name), let content = call.trailingClosure {
            let start = edges.count
            visit(Syntax(content), scope)
            roots.append(Root(name: name, site: source.site(token), edges: Array(edges[start...])))
            edges.removeSubrange(start...)
            return
        }
        if builders[name] != nil && (access == nil || access?.base?.trimmedDescription == "self") {
            expand(token, scope)
            if !call.arguments.isEmpty || call.trailingClosure != nil {
                scope.opaque = source.site(token)
                visitContents(call, scope, dataArguments: true)
            }
            return
        }
        if let base = access?.base, name.first?.isLowercase == true {
            // A modifier only supplies the expression to its left. Its own closures and
            // arguments are siblings, outside the modifier's environment.
            if name == "environment", let expression = call.arguments.first?.expression, call.arguments.count == 1 {
                if let supplier = expression.as(FunctionCallExprSyntax.self)?.calledExpression.lastToken(viewMode: .sourceAccurate),
                   supplier.text.first?.isUppercase == true {
                    let factory = expression.as(FunctionCallExprSyntax.self)?.calledExpression
                    scope.writes.append(source.reference(supplier, in: factory))
                } else if let model = variables[expression.trimmedDescription.replacingOccurrences(of: "self.", with: "")],
                          !model.name.hasSuffix("?"), !model.name.hasPrefix("Optional<") {
                    scope.writes.append(model)
                } else {
                    scope.unknownModifier(at: source.site(expression))
                }
            } else if !Self.modifiers.contains(name) && name != "environment" {
                scope.unknownModifier(at: source.site(token))
            }
            visit(Syntax(base), scope)
            if name != "environment" && name != "modifier" && !Self.actionModifiers.contains(name) {
                visitContents(call, incoming, dataArguments: !Self.viewArguments.contains(name))
            }
            return
        }
        let container = Self.containers.contains(name) && (access == nil || access?.base?.trimmedDescription == "SwiftUI")
        if !container {
            if name.first?.isUppercase == true {
                edges.append(Edge(view: source.reference(token, in: call.calledExpression), scope: scope))
            }
            scope.opaque = source.site(token)
        }
        // Button("Title") { ... } and Button { ... } label: { ... }
        // start with an action. Button(action: ...) { ... } starts with a label.
        let trailingAction = container && name == "Button" &&
            !call.arguments.contains { $0.label?.text == "action" }
        visitContents(call, scope, dataArguments: container && !Self.viewArguments.contains(name),
                      trailingAction: trailingAction)
    }

    mutating func visitContents(_ call: FunctionCallExprSyntax, _ scope: Scope,
                                dataArguments: Bool, trailingAction: Bool = false) {
        for argument in call.arguments {
            let label = argument.label?.text ?? ""
            if label == "action" || label == "onDismiss" { continue }
            if dataArguments && !Self.viewLabels.contains(label) { continue }
            visit(Syntax(argument.expression), scope)
        }
        if !trailingAction, let closure = call.trailingClosure { visit(Syntax(closure), scope) }
        for item in call.additionalTrailingClosures { visit(Syntax(item.closure), scope) }
    }
}
