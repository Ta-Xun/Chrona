package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func (view *dashboardWindow) toggleLocalAPI(filename string) {
	if view.localAPI != nil {
		view.localAPI.close()
		view.localAPI = nil
	} else {
		token := filepath.Join(filepath.Dir(filename), "api.token")
		api, err := openLocalAPI(filename, token, defaultAPIPort)
		if err != nil {
			showDashboardError(err)
			return
		}
		view.localAPI = api
		go func() {
			if err := api.serve(); err != nil {
				fmt.Fprintln(os.Stderr, "本机 API：", err)
			}
		}()
	}
	view.updateTrayTip()
	if view.visible {
		view.render()
	}
}
