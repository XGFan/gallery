package main

import (
	"fmt"
	"gallery"
	"gallery/config"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/XGFan/go-utils"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

var locateAndRead = utils.LocateAndRead
var unmarshalYAML = yaml.Unmarshal

func main() {
	conf := new(config.GalleryConfig)
	loadConfig(conf)
	conf.Setup()
	gin.SetMode(gin.ReleaseMode)
	engine := gin.Default()
	engine.Use(corsMiddleware(conf.CORSAllowedOrigins))
	gallery.Init(engine, *conf)
	openBrowser(fmt.Sprintf("http://localhost:%d/", conf.Port))
	_ = engine.Run(fmt.Sprintf(":%d", conf.Port))
}

func loadConfig(conf *config.GalleryConfig) {
	bytes, err := locateAndRead("gallery.yaml")
	if err != nil {
		if !os.IsNotExist(err) {
			log.Println("Read gallery.yaml fail, fallback")
		}
		return
	}

	log.Println("Load config from gallery.yaml")
	err = unmarshalYAML(bytes, conf)
	if err != nil {
		log.Println("Parse gallery.yaml fail, fallback")
	}
	log.Printf("Load Config: %+v", conf)
}

func corsMiddleware(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		normalized := strings.TrimRight(strings.TrimSpace(origin), "/")
		if normalized == "" || normalized == "*" {
			continue
		}
		allowed[normalized] = struct{}{}
	}

	return func(context *gin.Context) {
		context.Writer.Header().Set("Server", "SAIO")
		if len(allowed) > 0 {
			context.Writer.Header().Add("Vary", "Origin")
		}

		origin := context.GetHeader("Origin")
		if origin != "" {
			if _, ok := allowed[origin]; ok {
				context.Writer.Header().Set("Access-Control-Allow-Origin", origin)
				context.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				context.Writer.Header().Set("Access-Control-Allow-Headers", "Origin, Content-Type")
				if context.Request.Method == http.MethodOptions {
					context.AbortWithStatus(http.StatusNoContent)
					return
				}
				return
			}
			if context.Request.Method == http.MethodOptions {
				context.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
	}
}

func browserCommand(goos string, url string) (string, []string, bool) {
	switch goos {
	case "linux":
		return "xdg-open", []string{url}, true
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}, true
	case "darwin":
		return "open", []string{url}, true
	default:
		return "", nil, false
	}
}

func openBrowser(url string) {
	log.Printf("Open %s", url)
	command, args, ok := browserCommand(runtime.GOOS, url)
	if !ok {
		return
	}
	_ = exec.Command(command, args...).Start()
}
