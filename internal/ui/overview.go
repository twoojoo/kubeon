package ui

import (
	"context"
	"fmt"
	"image"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
	"k8s.io/apimachinery/pkg/util/duration"
)

const overviewGVR = "overview"

// OverviewView is the cluster dashboard.
type OverviewView struct {
	app     *session
	data    *backend.Overview
	cancel  context.CancelFunc
	list    widget.List
	ns      string
	cluster *backend.Cluster // the data's cluster
	usage   *metricsView     // history of the cluster
	cards4  [4]widget.Clickable
	warnCl  map[string]*widget.Clickable // by warning identity: rows reorder on refresh
}

func newOverview(a *session) *OverviewView {
	o := OverviewView{app: a, usage: newMetricsView(a)}
	o.list.Axis = layout.Vertical
	return &o
}

func (o *OverviewView) open(ns string) {
	o.close()
	if c := o.app.cluster; o.ns != ns || o.cluster != c {
		o.data, o.cluster = nil, c // no numbers of another namespace/cluster
	}
	o.ns = ns
	o.usage.show("", "")
	ctx, cancel := context.WithCancel(context.Background())
	o.cancel = cancel
	c := o.app.cluster
	go func() {
		t := time.NewTicker(3 * time.Second)
		defer t.Stop()
		for {
			d := c.Overview(ns)
			o.app.post(func() {
				if ctx.Err() == nil {
					o.data = &d
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func (o *OverviewView) close() {
	o.usage.stop()
	if o.cancel != nil {
		o.cancel()
		o.cancel = nil
	}
}

func (o *OverviewView) Layout(gtx C) D {
	th := o.app.th
	fill(gtx, pal.Bg)
	d := o.data
	if d == nil {
		return layout.Center.Layout(gtx, func(gtx C) D {
			return lbl(gtx, th, fontSans, 14, pal.TextDim, "Loading overview…")
		})
	}
	sections := []layout.Widget{
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return rbg(gtx, withAlpha(pal.Accent, 0x30), 7, func(gtx C) D {
						return inset(6).Layout(gtx, func(gtx C) D { return mdi(gtx, icDashboard, pal.Accent, 20) })
					})
				}),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 20, pal.TextBright, "Cluster overview") }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Rigid(func(gtx C) D { return badge(gtx, th, "namespace: "+nsLabel(o.ns), pal.Text, pal.Panel) }),
			)
		},
		func(gtx C) D { return o.unreadable(gtx, d) },
		func(gtx C) D { return o.cards(gtx, d) },
		func(gtx C) D { return o.capacity(gtx, d) },
		o.usage.section,
		func(gtx C) D { return o.phases(gtx, d) },
		func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return iconText(gtx, th, icWarning, 15, pal.TextBright, "Warnings") }),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Rigid(func(gtx C) D { return badge(gtx, th, itoa(len(d.Warnings)), pal.Warn, withAlpha(pal.Warn, 0x30)) }),
			)
		},
	}
	n := len(sections) + len(d.Warnings)
	if len(d.Errors) == 0 {
		sections = slices.Delete(sections, 1, 2)
		n--
	}
	return inset(20).Layout(gtx, func(gtx C) D {
		return material.List(th, &o.list).Layout(gtx, n, func(gtx C, i int) D {
			if i < len(sections) {
				return layout.Inset{Bottom: 16}.Layout(gtx, sections[i])
			}
			return o.warning(gtx, i-len(sections), &d.Warnings[i-len(sections)])
		})
	})
}

func card(gtx C, th *material.Theme, cl *widget.Clickable, ic *widget.Icon, title, value, sub string, accent colorNRGBA) D {
	return cl.Layout(gtx, func(gtx C) D {
		border := pal.Panel
		if cl.Hovered() {
			border = withAlpha(accent, 0xb0)
		}
		return rborder(gtx, border, pal.Panel, 10, func(gtx C) D {
			return cardBody(gtx, th, cl, ic, title, value, sub, accent)
		})
	})
}

func cardBody(gtx C, th *material.Theme, cl *widget.Clickable, ic *widget.Icon, title, value, sub string, accent colorNRGBA) D {
	return func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return inset(16).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 11, pal.TextDim, title) }),
						layout.Rigid(layout.Spacer{Height: 6}.Layout),
						layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 28, pal.TextBright, value) }),
						layout.Rigid(func(gtx C) D {
							if cl.Hovered() {
								return iconText(gtx, th, icCollapse, 12, pal.Accent, "View all")
							}
							return lbl(gtx, th, fontSans, 12, accent, sub)
						}),
					)
				}),
				layout.Rigid(func(gtx C) D {
					return rbg(gtx, withAlpha(accent, 0x28), 22, func(gtx C) D {
						return inset(11).Layout(gtx, func(gtx C) D { return mdi(gtx, ic, accent, 22) })
					})
				}),
			)
		})
	}(gtx)
}

// unreadable names the lists that could not be read, with the reason.
func (o *OverviewView) unreadable(gtx C, d *backend.Overview) D {
	what := slices.Sorted(maps.Keys(d.Errors))
	var b strings.Builder
	for i, k := range what {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("Cannot list " + k + ": " + d.Errors[k].Error())
	}
	return rborder(gtx, withAlpha(pal.Warn, 0x80), pal.Panel, 10, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return inset(12).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return mdi(gtx, icLock, pal.Warn, 18) }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Flexed(1, func(gtx C) D { return o.app.selText(gtx, "ovwerr", fontSans, 12, pal.Text, b.String(), 0) }),
			)
		})
	})
}

func (o *OverviewView) cards(gtx C, d *backend.Overview) D {
	th := o.app.th
	// an unreadable list is unknown, not empty
	val := func(what, v, sub string, c colorNRGBA) (string, string, colorNRGBA) {
		if d.Errors[what] != nil {
			return "—", "not readable", pal.Warn
		}
		return v, sub, c
	}
	nodeC := pal.Ok
	if d.NodesReady < d.Nodes {
		nodeC = pal.Warn
	}
	depC := pal.Ok
	if d.DeploymentsBad > 0 {
		depC = pal.Err
	}
	bad := d.PodPhases["Failing"] + d.PodPhases["Failed"]
	podC := pal.Ok
	if bad > 0 {
		podC = pal.Err
	}
	targets := [4]string{"v1/nodes", "v1/pods", "apps/v1/deployments", "v1/namespaces"}
	for i := range o.cards4 {
		if o.cards4[i].Clicked(gtx) {
			o.app.openResource(targets[i])
			return D{}
		}
	}
	items := []layout.Widget{
		func(gtx C) D {
			v, sub, c := val("nodes", fmt.Sprintf("%d / %d", d.NodesReady, d.Nodes), "ready", nodeC)
			return card(gtx, th, &o.cards4[0], icNode, "NODES", v, sub, c)
		},
		func(gtx C) D {
			v, sub, c := val("pods", itoa(d.Pods), fmt.Sprintf("%d failing", bad), podC)
			return card(gtx, th, &o.cards4[1], icPod, "PODS", v, sub, c)
		},
		func(gtx C) D {
			v, sub, c := val("deployments", itoa(d.Deployments), fmt.Sprintf("%d unavailable", d.DeploymentsBad), depC)
			return card(gtx, th, &o.cards4[2], icDeploy, "DEPLOYMENTS", v, sub, c)
		},
		func(gtx C) D {
			v, sub, c := val("namespaces", itoa(d.Namespaces), "total", pal.Info)
			return card(gtx, th, &o.cards4[3], icNamespace, "NAMESPACES", v, sub, c)
		},
	}
	var ch []layout.FlexChild
	for i, w := range items {
		if i > 0 {
			ch = append(ch, layout.Rigid(layout.Spacer{Width: 12}.Layout))
		}
		ch = append(ch, layout.Flexed(1, w))
	}
	return layout.Flex{}.Layout(gtx, ch...)
}

func (o *OverviewView) capacity(gtx C, d *backend.Overview) D {
	th := o.app.th
	cpu, mem := backend.HumanMilli, backend.HumanBytes
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			return meter(gtx, th, icCPU, "CPU", d.CPURequests, d.CPUUsage, d.CPUCapacity, cpu)
		}),
		layout.Rigid(layout.Spacer{Width: 12}.Layout),
		layout.Flexed(1, func(gtx C) D {
			return meter(gtx, th, icMem, "Memory", d.MemRequests, d.MemUsage, d.MemCapacity, mem)
		}),
	)
}

// meter shows requests (and usage when metrics-server is present) vs allocatable.
func meter(gtx C, th *material.Theme, ic *widget.Icon, title string, req, usage, capacity int64, f func(int64) string) D {
	return rbg(gtx, pal.Panel, 10, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return inset(16).Layout(gtx, func(gtx C) D {
			bar := func(gtx C, v int64, c colorNRGBA, label string) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return lbl(gtx, th, fontSans, 12, pal.Text, label)
					}),
					layout.Rigid(layout.Spacer{Height: 4}.Layout),
					layout.Rigid(func(gtx C) D {
						w, h := gtx.Constraints.Max.X, gtx.Dp(8)
						fillRRect(gtx, pal.Bg, image.Rect(0, 0, w, h), h/2)
						if capacity > 0 && v > 0 {
							fw := max(h, int(float64(w)*min(1, float64(v)/float64(capacity))))
							fillRRect(gtx, c, image.Rect(0, 0, fw, h), h/2)
						}
						return D{Size: image.Pt(w, h)}
					}),
				)
			}
			pct := func(v int64) string {
				if capacity == 0 {
					return "0%"
				}
				return fmt.Sprintf("%.0f%%", 100*float64(v)/float64(capacity))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return mdi(gtx, ic, pal.Accent, 18) }),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 14, pal.TextBright, title) }),
						layout.Flexed(1, layout.Spacer{}.Layout),
						layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 12, pal.TextDim, "allocatable "+f(capacity)) }),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(func(gtx C) D {
					if usage < 0 {
						return lbl(gtx, th, fontSans, 12, pal.TextDim, "Usage: metrics-server not available")
					}
					return bar(gtx, usage, pal.Accent, "Usage "+f(usage)+" ("+pct(usage)+")")
				}),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(func(gtx C) D {
					return bar(gtx, req, pal.Info, "Requests "+f(req)+" ("+pct(req)+")")
				}),
			)
		})
	})
}

// phaseColor is the color of a pod phase in the status bar and its legend.
func phaseColor(phase string) colorNRGBA {
	switch phase {
	case "Running":
		return pal.Ok
	case "Pending":
		return pal.Warn
	case "Failing", "Failed":
		return pal.Err
	case "Terminating":
		return rgb(0xc792ea)
	}
	return pal.TextDim
}

func (o *OverviewView) phases(gtx C, d *backend.Overview) D {
	th := o.app.th
	keys := make([]string, 0, len(d.PodPhases))
	for k := range d.PodPhases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return rbg(gtx, pal.Panel, 10, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return inset(16).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return iconText(gtx, th, icPod, 14, pal.TextBright, "Pod status") }),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(func(gtx C) D {
					w, h := gtx.Constraints.Max.X, gtx.Dp(12)
					cl := clip.UniformRRect(image.Rect(0, 0, w, h), h/2).Push(gtx.Ops)
					defer cl.Pop()
					fillRect(gtx, pal.Bg, image.Rect(0, 0, w, h))
					x := 0
					for _, k := range keys {
						if d.Pods == 0 {
							break
						}
						pw := w * d.PodPhases[k] / d.Pods
						fillRect(gtx, phaseColor(k), image.Rect(x, 0, x+pw, h))
						x += pw
					}
					return D{Size: image.Pt(w, h)}
				}),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(func(gtx C) D {
					var ch []layout.FlexChild
					for _, k := range keys {
						k := k
						ch = append(ch, layout.Rigid(func(gtx C) D {
							return layout.Inset{Right: unit.Dp(18)}.Layout(gtx, func(gtx C) D {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx C) D {
										return dot(gtx, phaseColor(k), 9)
									}),
									layout.Rigid(layout.Spacer{Width: 6}.Layout),
									layout.Rigid(func(gtx C) D {
										return lbl(gtx, th, fontSans, 12, pal.Text, fmt.Sprintf("%s %d", k, d.PodPhases[k]))
									}),
								)
							})
						}))
					}
					return layout.Flex{}.Layout(gtx, ch...)
				}),
			)
		})
	})
}

// warningTarget maps "Kind/name" + namespace to a gvr and path.
func (o *OverviewView) warningTarget(w *backend.EventInfo) (string, string, bool) {
	kind, name, ok := strings.Cut(w.Object, "/")
	if !ok {
		return "", "", false
	}
	gvr, ok := o.app.cluster.LookupAlias(kind)
	if !ok {
		return "", "", false
	}
	if o.app.cluster.IsNamespaced(gvr) && w.Namespace != "" {
		return gvr, w.Namespace + "/" + name, true
	}
	return gvr, name, true
}

func warnKey(w *backend.EventInfo) string { return w.Namespace + "|" + w.Object + "|" + w.Reason }

func (o *OverviewView) warning(gtx C, i int, w *backend.EventInfo) D {
	th := o.app.th
	if o.warnCl == nil {
		o.warnCl = map[string]*widget.Clickable{}
	}
	k := warnKey(w)
	cl := o.warnCl[k]
	if cl == nil {
		cl = new(widget.Clickable)
		o.warnCl[k] = cl
	}
	gvr, path, linkable := o.warningTarget(w)
	if linkable && cl.Clicked(gtx) {
		o.app.goTo(gvr, path)
	}
	return layout.Inset{Bottom: 6}.Layout(gtx, func(gtx C) D {
		bgc := pal.Panel
		if linkable && cl.Hovered() {
			bgc = pal.Hover
		}
		cg := gtx
		if !linkable { // hover only: no hand cursor for a row that does nothing
			cg = gtx.Disabled()
		}
		return cl.Layout(cg, func(gtx C) D {
			return rbg(gtx, bgc, 8, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return insetHV(14, 10).Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D { return mdi(gtx, icWarning, pal.Warn, 15) }),
								layout.Rigid(layout.Spacer{Width: 8}.Layout),
								layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 13, pal.Warn, w.Reason) }),
								layout.Rigid(layout.Spacer{Width: 10}.Layout),
								layout.Flexed(1, func(gtx C) D {
									return lbl(gtx, th, fontSans, 13, pal.TextBright, w.Namespace+"  ·  "+w.Object)
								}),
								layout.Rigid(func(gtx C) D {
									age := duration.HumanDuration(time.Since(w.Last))
									return lbl(gtx, th, fontSans, 12, pal.TextDim, fmt.Sprintf("×%d  %s ago", w.Count, age))
								}),
							)
						}),
						layout.Rigid(func(gtx C) D {
							l := material.Body2(th, w.Message)
							l.Color = pal.Text
							l.MaxLines = 2
							return l.Layout(gtx)
						}),
					)
				})
			})
		})
	})
}
