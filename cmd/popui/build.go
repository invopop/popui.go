package main

import (
	"context"
	"io"
	"log"
	"os"
	"path"

	"github.com/a-h/templ"
	"github.com/invopop/popui.go"
	"github.com/invopop/popui.go/internal/docs"
	"github.com/invopop/popui.go/internal/docs/playground"
	"github.com/spf13/cobra"
)

type buildOpts struct {
	*rootOpts
}

func build(o *rootOpts) *buildOpts {
	return &buildOpts{rootOpts: o}
}

const (
	buildOutputPath = "public"
	buildAssetsPath = "assets"
)

func (s *buildOpts) cmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Generate the popui documentation in the /public folder",
		RunE:  s.run,
	}

	return cmd
}

func (s *buildOpts) run(_ *cobra.Command, _ []string) error {
	// Prepare output folder
	err := createFolder(buildOutputPath)
	if err != nil {
		log.Fatalf("Error: %v", err)
	}

	// Render the documentation page
	err = renderPage(buildOutputPath, "index.html", docs.Index())
	if err != nil {
		log.Fatalf("Error rendering index page: %v", err)
	}

	// Render the example pages that `popui serve` serves
	for _, r := range exampleRoutes {
		if err := renderPage(buildOutputPath, r.file(), r.Component); err != nil {
			log.Fatalf("Error rendering example page %s: %v", r.Path, err)
		}
	}
	log.Printf("%d example pages published", len(exampleRoutes))

	// Copy over the static assets
	publicAssetPath := path.Join(buildOutputPath, popui.AssetPath, "assets")
	err = createFolder(publicAssetPath)
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	err = copyFile(path.Join(buildAssetsPath, "popui.css"), path.Join(publicAssetPath, "popui.css"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	log.Printf("CSS file published")
	err = copyFile(path.Join(buildAssetsPath, "popui.js"), path.Join(publicAssetPath, "popui.js"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	log.Printf("JS file published")
	err = copyFile(path.Join(buildAssetsPath, "playpen-sans.woff2"), path.Join(publicAssetPath, "playpen-sans.woff2"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	err = copyFile(path.Join(buildAssetsPath, "playpen-sans.LICENSE.txt"), path.Join(publicAssetPath, "playpen-sans.LICENSE.txt"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	log.Printf("Playpen Sans font published")
	err = copyFile(path.Join(buildAssetsPath, "geist-mono.woff2"), path.Join(publicAssetPath, "geist-mono.woff2"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	log.Printf("Geist Mono font published")

	// Copy over the docs specific assets
	docsAssetsOutPath := path.Join(buildOutputPath, "assets")
	err = createFolder(docsAssetsOutPath)
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	err = copyFile(path.Join("internal/docs/assets", "prism-popui.css"), path.Join(docsAssetsOutPath, "prism-popui.css"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	log.Printf("Prism CSS file published")

	scriptsOutPath := path.Join(docsAssetsOutPath, "scripts")
	err = createFolder(scriptsOutPath)
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	err = copyFile(path.Join("internal/docs/assets/scripts", "docs.js"), path.Join(scriptsOutPath, "docs.js"))
	if err != nil {
		log.Fatalf("Error: %v", err)
	}
	log.Printf("Docs JS file published")

	// Experimental jsonui playground, including its WebAssembly build
	if err := playground.Publish(path.Join(buildOutputPath, playground.Path)); err != nil {
		log.Fatalf("Error publishing jsonui playground: %v", err)
	}
	log.Printf("jsonui playground published")

	return nil
}

func renderPage(basePath, pagePath string, component templ.Component) error {
	fullPath := path.Join(basePath, pagePath)
	dir := path.Dir(fullPath)

	// Create directory structure
	if err := createFolder(dir); err != nil {
		return err
	}

	// Create file
	f, err := os.Create(fullPath)
	if err != nil {
		return err
	}
	defer func() {
		if err := f.Close(); err != nil {
			log.Printf("Failed to close file: %v", err)
		}
	}()

	// Render component
	return component.Render(context.Background(), f)
}

// copyFile copies a file from source to destination path
func copyFile(src, dst string) error {
	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() {
		if err := source.Close(); err != nil {
			log.Printf("Failed to close source file: %v", err)
		}
	}()

	destination, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if err := destination.Close(); err != nil {
			log.Printf("Failed to close destination file: %v", err)
		}
	}()

	_, err = io.Copy(destination, source)
	return err
}

// createFolder creates a folder if it does not exist
func createFolder(folderPath string) error {
	_, err := os.Stat(folderPath)
	if os.IsNotExist(err) {
		err := os.MkdirAll(folderPath, 0755)
		if err != nil {
			return err
		}
		log.Printf("Folder created: %s\n", folderPath)
	} else if err != nil {
		return err
	}
	return nil
}
