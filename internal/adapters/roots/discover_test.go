package roots

import (
	"slices"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestSwiftTargetPathAfterNestedDependency(t *testing.T) {
	var r sdk.Root
	swiftPackage(&r, `
        // .target(name: "Commented")
        .target(
            name: "Client",
            dependencies: [.product(name: "Extras", package: "extra")],
            path: "Lib/Custom"
        ),
        .testTarget(name: "ClientTests"),
        .plugin(name:"Generator", capability: .buildTool())
    `)
	if !slices.Equal(r.Targets, []string{"Lib/Custom", "Tests/ClientTests", "Plugins/Generator"}) {
		t.Fatal(r.Targets)
	}
}
