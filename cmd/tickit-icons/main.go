// Command tickit-icons draws the installed app's icons (FR-160) from
// tickit's mark, ui.AppIcons, into internal/web/static/icons. Run it from
// the repository's root after a change to the mark or the icons, and commit
// the files; TestAppIcons fails while they differ from what it draws.
package main

import (
	"flag"
	"image/png"
	"log"
	"os"
	"path/filepath"

	"github.com/zweiundeins/tickit/internal/ui"
)

func main() {
	dir := flag.String("dir", "internal/web/static/icons", "where to write the PNGs")
	flag.Parse()
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		log.Fatal(err)
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	for _, spec := range ui.AppIcons {
		f, err := os.Create(filepath.Join(*dir, spec.Name))
		if err != nil {
			log.Fatal(err)
		}
		if err := enc.Encode(f, ui.AppIcon(spec)); err != nil {
			log.Fatal(err)
		}
		if err := f.Close(); err != nil {
			log.Fatal(err)
		}
	}
}
