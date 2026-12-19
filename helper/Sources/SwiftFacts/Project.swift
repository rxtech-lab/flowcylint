import Foundation

struct Request: Decodable {
    let files: [String]
    let project: String
    let target: String
    let excluded: [String]
}

struct Issue: Error, CustomStringConvertible {
    let description: String
    init(_ description: String) { self.description = description }
}

// Include explicit Sources phase members and Xcode's synchronized folders.
// A file from a different target is never local evidence for this one.
struct Project {
    var active = ""
    var modules = [String: String]()
    var ambiguous = Set<String>()

    mutating func register(_ path: String, owner: String) {
        if let previous = modules[path], previous != owner {
            if owner == active || previous == active { modules[path] = active }
            else { ambiguous.insert(path) }
        } else { modules[path] = owner }
    }

    init(_ request: Request) throws {
        guard !request.project.isEmpty else {
            for file in request.files {
                let parts = file.split(separator: "/")
                let module = parts.firstIndex(of: "Sources").flatMap {
                    $0 + 2 < parts.count ? String(parts[$0 + 1]) : nil
                }
                modules[file] = module ?? "."
            }
            return
        }
        let contents = try Data(contentsOf: URL(fileURLWithPath: request.project + "/project.pbxproj"))
        guard let plist = try PropertyListSerialization.propertyList(from: contents, format: nil) as? [String: Any],
              let objects = plist["objects"] as? [String: [String: Any]] else {
            throw Issue("Cannot decode Xcode project")
        }
        let targets = objects.values.filter { $0["isa"] as? String == "PBXNativeTarget" }
        active = request.target
        if active.isEmpty {
            let apps = targets.filter { $0["productType"] as? String == "com.apple.product-type.application" }
            if apps.count == 1 { active = apps[0]["name"] as? String ?? "" }
            else if targets.count == 1 { active = targets[0]["name"] as? String ?? "" }
        }
        guard !active.isEmpty else { throw Issue("Select an Xcode scheme to inspect SwiftUI") }

        var parent = [String: String]()
        for (id, object) in objects {
            for child in object["children"] as? [String] ?? [] { parent[child] = id }
        }
        let base = URL(fileURLWithPath: request.project).deletingLastPathComponent()
        func url(_ id: String) -> URL? {
            var current: String? = id
            var parts = [String]()
            var visited = Set<String>()
            while let next = current, let obj = objects[next] {
                guard visited.insert(next).inserted else { return nil }
                if let path = obj["path"] as? String { parts.append(path) }
                let tree = obj["sourceTree"] as? String ?? "<group>"
                if tree == "SOURCE_ROOT" { break }
                guard tree == "<group>" else { return nil }
                current = parent[next]
            }
            return base.appendingPathComponent(parts.reversed().joined(separator: "/")).standardizedFileURL
        }
        let files = Dictionary(request.files.map {
            (URL(fileURLWithPath: $0).standardizedFileURL.path, $0)
        }, uniquingKeysWith: { first, _ in first })
        for target in targets {
            guard let name = target["name"] as? String else { continue }
            for phaseID in target["buildPhases"] as? [String] ?? [] {
                guard let phase = objects[phaseID], phase["isa"] as? String == "PBXSourcesBuildPhase" else { continue }
                for member in phase["files"] as? [String] ?? [] {
                    if let ref = objects[member]?["fileRef"] as? String, let file = url(ref),
                       let path = files[file.path] { register(path, owner: name) }
                }
            }
            for group in target["fileSystemSynchronizedGroups"] as? [String] ?? [] {
                guard let directory = url(group) else { continue }
                var skipped = Set<String>()
                for id in objects[group]?["exceptions"] as? [String] ?? [] {
                    if let ref = objects[id]?["target"] as? String, objects[ref]?["name"] as? String == name {
                        skipped.formUnion(objects[id]?["membershipExceptions"] as? [String] ?? [])
                    }
                }
                let prefix = directory.path + "/"
                for (absolute, path) in files where absolute.hasPrefix(prefix) {
                    if !skipped.contains(String(absolute.dropFirst(prefix.count))) { register(path, owner: name) }
                }
            }
        }
        for path in ambiguous where modules[path] != active { modules[path] = nil }
        for path in request.files {
            if request.excluded.contains(where: { fnmatch($0, path, 0) == 0 || fnmatch($0, (path as NSString).lastPathComponent, 0) == 0 }) {
                modules[path] = nil
            }
        }
        guard modules.values.contains(active) else { throw Issue("No Swift source membership found for \(active)") }
    }
}
