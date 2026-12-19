// Port of Jellyfin.Api/Controllers/ScheduledTasksController.cs backed by
// jf.AddJob jobs that declare a Key.
package api

import (
	"github.com/amitbet/dynapp-agent/wasmserver"

	"github.com/amitbet/jellyfin-server/server/jf"
)

func init() {
	jf.Route("GET", "/ScheduledTasks", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		hidden := c.QueryBool("isHidden")
		enabled := c.QueryBool("isEnabled")
		out := []jf.TaskInfo{}
		for _, t := range jf.TaskInfos() {
			if hidden != nil && *hidden != t.IsHidden {
				continue
			}
			if enabled != nil && !*enabled {
				continue
			}
			out = append(out, t)
		}
		return jf.JSON(out)
	})
	jf.Route("GET", "/ScheduledTasks/{taskId}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		for _, t := range jf.TaskInfos() {
			if t.ID == jf.FormatID(c.Param("taskId")) {
				return jf.JSON(t)
			}
		}
		return nil, jf.NotFound("")
	})
	jf.Route("POST", "/ScheduledTasks/Running/{taskId}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		j := jf.JobByTaskID(c.Param("taskId"))
		if j == nil {
			return nil, jf.NotFound("")
		}
		var err error
		if j.Trigger != nil {
			err = j.Trigger()
		} else {
			err = jf.TriggerJob(j.Name)
		}
		if err != nil {
			return nil, err
		}
		jf.NotifyScheduledTasks(true)
		return jf.NoContent()
	})
	jf.Route("DELETE", "/ScheduledTasks/Running/{taskId}", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		j := jf.JobByTaskID(c.Param("taskId"))
		if j == nil {
			return nil, jf.NotFound("")
		}
		if j.Cancel != nil {
			if err := j.Cancel(); err != nil {
				return nil, err
			}
		}
		return jf.NoContent()
	})
	// Triggers are fixed by the job code; accept and ignore updates.
	jf.Route("POST", "/ScheduledTasks/{taskId}/Triggers", jf.Elevated, func(c *jf.Ctx) (*wasmserver.Response, error) {
		if jf.JobByTaskID(c.Param("taskId")) == nil {
			return nil, jf.NotFound("")
		}
		return jf.NoContent()
	})
}
