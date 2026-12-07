// This file only fences web/ (and its node_modules) off from the root Go
// module, so `go test ./...` never picks up Go files shipped inside npm packages.
module pullabel-web-fence
