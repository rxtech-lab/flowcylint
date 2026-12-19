import Foundation
import SwiftParser
import SwiftSyntax
if CommandLine.arguments.dropFirst().first == "--version" {
    print(1)
    exit(0)
}

do {
    let request = try JSONDecoder().decode(Request.self, from: FileHandle.standardInput.readDataToEndOfFile())
    let project = try Project(request)
    var graph = Graph()
    for (file, module) in project.modules.sorted(by: { $0.key < $1.key }) {
        var inspector = Inspector(source: try Source(path: file, module: module),
                                  active: project.active.isEmpty || module == project.active)
        inspector.inspect()
        graph.models += inspector.graph.models
        graph.views += inspector.graph.views
        graph.roots += inspector.graph.roots
        graph.issues += inspector.graph.issues
    }
    if graph.roots.isEmpty, let read = graph.views.flatMap(\.reads).first {
        graph.issues.append(Problem(message: "No scene or preview root found", site: read.site))
    }
    FileHandle.standardOutput.write(try JSONEncoder().encode(graph))
} catch {
    FileHandle.standardError.write(Data("\(error)\n".utf8))
    exit(2)
}
