package webui

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"unicode"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/util"
)

func (s *Server) parseNodeAddresses(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Addresses string `json:"addresses"`
	}
	if !decode(w, r, &body) {
		return
	}
	addresses := make([]string, 0)
	for _, item := range strings.FieldsFunc(body.Addresses, func(c rune) bool {
		return unicode.IsSpace(c) || c == ',' || c == '，'
	}) {
		start, end, hasRange := strings.Cut(item, "-")
		if ip := net.ParseIP(start); hasRange && ip != nil && ip.To4() != nil {
			if !strings.Contains(end, ".") {
				end = start[:strings.LastIndex(start, ".")+1] + end
			}
			expanded := util.GetAvailableIPRange(start, end)
			if len(expanded) == 0 {
				fail(w, http.StatusBadRequest, fmt.Errorf("IP 范围无效：%s，请使用 192.168.102.100-120 或完整起止地址", item))
				return
			}
			addresses = append(addresses, expanded...)
		} else {
			addresses = append(addresses, item)
		}
	}
	sendJSON(w, http.StatusOK, map[string]any{"addresses": addresses})
}
