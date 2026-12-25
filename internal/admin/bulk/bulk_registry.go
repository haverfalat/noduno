package bulk

import "noduno/pkg/core/actions"

func Registry() []Action {
	defs := actions.BulkEligible()
	out := make([]Action, 0, len(defs))
	for _, def := range defs {
		if h, ok := bulkHandlers[def.ID]; ok {
			out = append(out, Action{ActionDef: def, Handler: h})
		}
	}
	return out
}

var bulkHandlers = map[string]bulkHandler{
	"term.run":         bulkTermRun,
	"notify.popup":     bulkNotifyPopup,
	"sys.info":         bulkSysInfo,
	"sys.sleep":        bulkSysSleep,
	"sys.reboot":       bulkSysReboot,
	"sys.shutdown":     bulkSysShutdown,
	"device.restrict":  bulkDeviceRestrict,
	"device.demo.stop": bulkDeviceDemoStop,
	"web.open":         bulkWebOpen,
	"media.play":       bulkMediaPlay,
	"media.stop":       bulkMediaStop,
	"media.pause":      bulkMediaPause,
	"media.resume":     bulkMediaResume,
	"sys.hardware":     bulkSysHardware,
	"sys.eject":        bulkSysEject,
	"svc.restart":      bulkSvcRestart,
	"svc.start":        bulkSvcStart,
	"svc.stop":         bulkSvcStop,
	"svc.startup":      bulkSvcStartup,
	"svc.list":         bulkSvcList,
	"proc.search":      bulkProcSearch,
	"proc.kill_name":   bulkProcKillName,
	"diag.ping":        bulkDiagPing,
	"diag.dns":         bulkDiagDNS,
	"diag.security":    bulkDiagSecurity,
	"diag.traceroute":  bulkDiagTraceroute,
	"diag.conns":       bulkDiagConns,
	"diag.logs":        bulkDiagLogs,
	"sw.apps":          bulkSwApps,
	"files.upload":     bulkFilesUpload,
	"files.download":   bulkFilesDownload,
	"files.list":       bulkFilesList,
	"files.copy":       bulkFilesCopy,
	"files.move":       bulkFilesMove,
	"files.mkdir":      bulkFilesMkdir,
	"files.delete":     bulkFilesDelete,
	"cfg.agent":        bulkCfgAgent,
	"agent.restart":    bulkAgentRestart,
	"agent.revoke":     bulkAgentRevoke,
	"export.json":      bulkExportJSON,
}
