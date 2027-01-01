package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/spf13/cobra"
)

func newCrewMapCommand() *cobra.Command {
	var name, host string
	var all, hosts, watch, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "crew-map",
		Short: "Show agents, their work, recent interactions and pane usage",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			target, sess := splitHostSession(name)
			if host != "" {
				target = host
				all = true
			}
			if !hosts {
				return showCrew(cmd.OutOrStdout(), target, sess, all, watch, jsonOutput)
			}
			raw, err := askHostLinks(nil, hostLinksLimit, jsonOutput)
			if err != nil {
				return err
			}
			var res struct {
				Hosts []hostReport `json:"hosts"`
			}
			if err := jsonx.Unmarshal(raw, &res); err != nil {
				return err
			}
			var mu sync.Mutex
			var wg sync.WaitGroup
			targets := append([]hostReport{{Host: federation.LocalHostName}}, res.Hosts...)
			snapshots := make([]session.CrewMap, len(targets))
			var received bool
			for i, h := range targets {
				wg.Go(func() {
					err := errNoAnswerYet
					if watch || !h.connecting() {
						err = readCrew(h.Host, "", true, watch, func(view session.CrewMap) error {
							mu.Lock()
							defer mu.Unlock()
							received = true
							if !watch {
								snapshots[i] = view
								return nil
							}
							return printCrew(cmd.OutOrStdout(), view, jsonOutput)
						})
					}
					if err != nil {
						mu.Lock()
						fmt.Fprintln(cmd.ErrOrStderr(), plainLine(h.Host+" "+err.Error()))
						mu.Unlock()
					}
				})
			}
			wg.Wait()
			if !received {
				return errors.New("no host returned a crew map. Check the host connections")
			}
			if watch {
				return nil
			}
			views := snapshots[:0]
			for _, v := range snapshots {
				if v.Host == "" {
					continue
				}
				if !jsonOutput {
					if err := printCrew(cmd.OutOrStdout(), v, false); err != nil {
						return err
					}
				}
				views = append(views, v)
			}
			if jsonOutput {
				return printJSON(map[string]any{"hosts": views})
			}
			return nil
		},
	}
	addSessionFlag(cmd, &name)
	addJSONFlag(cmd, &jsonOutput)
	cmd.Flags().StringVar(&host, "host", "", "Show all sessions on this machine or a linked host")
	cmd.Flags().BoolVar(&hosts, "all-hosts", false, "Include every session on this machine and its linked hosts")
	cmd.Flags().BoolVar(&all, "all-sessions", false, "Include every session on this machine")
	cmd.Flags().BoolVar(&watch, "watch", false, "Show changes after the first snapshot")
	cmd.MarkFlagsMutuallyExclusive("session", "host", "all-hosts", "all-sessions")
	return cmd
}

func showCrew(w io.Writer, host, name string, all, watch, jsonOutput bool) error {
	err := readCrew(host, name, all, watch, func(view session.CrewMap) error {
		return printCrew(w, view, jsonOutput)
	})
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	return nil
}

func readCrew(host, name string, all, watch bool, show func(session.CrewMap) error) error {
	t, err := dialHost(host)
	if err != nil {
		return err
	}
	defer t.Close()
	return t.crew(name, all, watch, show)
}

func (t *verbTarget) crew(name string, all, watch bool, show func(session.CrewMap) error) error {
	params := map[string]any{"session": name, "all_sessions": all, "watch": watch}
	raw, err := t.client.Call("crew-map", params)
	legacy := daemonclient.VerbErrCode(err) == session.ErrVerbUnknownVerb
	if legacy && t.host == "" {
		return show(session.CrewMap{
			Type: "crew_map", Host: federation.LocalHostName, Untrusted: true,
			Reason: "older_daemon",
			Body:   "This machine runs an older tuios. Run 'tuios daemon upgrade' to see its agents.",
		})
	}
	if legacy {
		delete(params, "watch")
		raw, err = t.client.Call("list-agents", params)
		if err != nil {
			return t.explain("list-agents", err)
		}
	}
	if err != nil {
		return t.explain("crew-map", err)
	}
	for {
		var view session.CrewMap
		if err := jsonx.Unmarshal(raw, &view); err != nil {
			return err
		}
		view.Host, view.Untrusted = cmp.Or(t.host, federation.LocalHostName), true
		if legacy {
			view.Type = "crew_map"
			view.Events = []session.CrewEvent{}
			var list struct {
				Agents []struct {
					Meta      map[string]string `json:"meta"`
					StartedBy *session.PaneRef  `json:"started_by"`
				} `json:"agents"`
			}
			if err := jsonx.Unmarshal(raw, &list); err != nil {
				return err
			}
			for i, a := range list.Agents {
				row := &view.Agents[i]
				row.Model, row.Plan, row.Cost = a.Meta["model"], a.Meta["plan"], a.Meta["cost"]
				if row.Parent == nil {
					row.Parent = a.StartedBy
				}
			}
		}
		if watch && view.Type == session.EventSubscriptionEnded {
			return show(view)
		}
		if view.Type != "crew_map" && view.Type != "crew_delta" {
			return errors.New("the crew subscription ended. Open the map again")
		}
		if err := show(view); err != nil || !watch || legacy {
			return err
		}
		raw, err = t.client.ReadEventLine(0)
		if err != nil {
			return err
		}
	}
}

func printCrew(w io.Writer, view session.CrewMap, jsonOutput bool) error {
	if jsonOutput {
		raw, err := jsonx.Marshal(view)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(w, string(raw))
		return err
	}
	host := plainLine(view.Host)
	if view.Type == session.EventSubscriptionEnded || view.Reason == "older_daemon" {
		_, err := fmt.Fprintln(w, host, plainLine(cmp.Or(view.Body, view.Reason)))
		return err
	}
	if view.Type == "crew_map" && len(view.Agents) == 0 {
		fmt.Fprintln(w, host, "No agents.")
	}
	for _, a := range view.Agents {
		var parent, root, percent, tokens string
		if a.Parent != nil {
			parent = "parent " + shortWindowID(a.Parent.Window)
		} else if a.LinkLead != nil {
			parent = "parent " + crewEndpoint(a.LinkLead.Machine, a.LinkLead.Window)
		}
		if a.Root != nil {
			root = "root " + shortWindowID(a.Root.Window)
		}
		if c := a.Context; c != nil {
			if c.Percent != nil {
				percent = fmt.Sprintf("context %d%%", *c.Percent)
			}
			if c.Tokens > 0 {
				tokens = fmt.Sprintf("%d tokens", c.Tokens)
			}
		}
		cols := []string{host + "/" + a.Session, shortWindowID(a.Window), a.Name, strings.TrimSpace(a.Harness + " " + a.Model),
			strings.TrimSpace(a.State + " " + a.Reason), agoOf(a.Since), parent, root, percent, tokens, a.Plan, a.Cost, cmp.Or(a.Work, a.Message)}
		line := cols[:0]
		for _, s := range cols {
			if s != "" {
				line = append(line, s)
			}
		}
		fmt.Fprintln(w, plainLine(strings.Join(line, "  ")))
	}
	for _, e := range view.Events {
		from, to := crewEndpoint(e.FromHost, e.From), crewEndpoint(e.ToHost, e.To)
		endpoints := from + to
		if from != "" && to != "" {
			endpoints = from + " -> " + to
		}
		fmt.Fprintln(w, host+"/"+plainLine(e.Session), time.Unix(0, e.At).Format("15:04:05"), plainLine(e.Kind), strings.TrimSpace(endpoints+" "+plainLine(e.Title)))
	}
	for i, p := range view.Samples {
		if i+1 < len(view.Samples) && view.Samples[i+1].Window == p.Window {
			continue
		}
		cpu := "?"
		if p.CPU != nil {
			cpu = fmt.Sprintf("%.1f%%", *p.CPU)
		}
		fmt.Fprintf(w, "%s  %s  CPU %s  %.1f MiB\n", host, plainLine(shortWindowID(p.Window)), cpu, float64(p.Memory)/(1<<20))
	}
	for _, id := range view.Removed {
		fmt.Fprintln(w, host, "removed", plainLine(shortWindowID(id)))
	}
	return nil
}

func crewEndpoint(host, id string) string {
	if host != "" {
		host += "/"
	}
	return plainLine(host + shortWindowID(id))
}
