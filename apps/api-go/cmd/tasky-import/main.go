package main

import (
	"encoding/json"
	"fmt"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/importer"
	"os"
	"strings"
)

func main() { os.Exit(run(os.Args[1:])) }
func run(args []string) int {
	inventory := false
	if len(args) > 0 && args[0] == "--inventory" {
		inventory = true
		args = args[1:]
	}
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		return usage()
	}
	root := args[0]
	apply, backup := false, false
	for _, f := range args[1:] {
		switch f {
		case "--apply":
			if apply {
				return usage()
			}
			apply = true
		case "--respaldo-confirmado":
			if backup {
				return usage()
			}
			backup = true
		default:
			return usage()
		}
	}
	if inventory && (apply || backup) {
		return usage()
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if inventory {
		i, e := importer.Inventariar(root)
		if e != nil {
			fmt.Fprintln(os.Stderr, "No se pudo inventariar el directorio.")
			return 1
		}
		enc.Encode(i)
		return 0
	}
	if apply && !backup {
		return usage()
	}
	r, e := importer.Migrar(root, apply, backup)
	if e != nil {
		fmt.Fprintln(os.Stderr, `{"bloqueado":true,"tipo":"configuracion_u_origen_invalido"}`)
		return 1
	}
	enc.Encode(r)
	if r.Blocked {
		return 1
	}
	return 0
}
func usage() int {
	fmt.Fprintln(os.Stderr, "Uso: tasky-import [--inventory] <copia-storage> [--apply --respaldo-confirmado]")
	return 2
}
