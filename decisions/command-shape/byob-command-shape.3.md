---
id: byob-command-shape.3
title: Cobra command groups for semantic help; root only aggregates
type: byob
priority: 2
status: open
parent: byob-command-shape
labels:
  - command-shape
---

## Description

Problem: `mytool --help` listing 30 commands alphabetically is
useless until you already know which command you want.

Idea: define a few `cobra.Group`s on the root (core, query, admin,
setup, info) and set `cmd.GroupID` on each feature. The root only
imports feature packages and wires their constructors into groups.

Tradeoffs: a new group is a root-command edit. Keep three to six
groups; don't invent one per command or nest them deeply.

## Design

```go
root := &cobra.Command{Use: "mytool"}
root.AddGroup(
    &cobra.Group{ID: "core",  Title: "Core commands:"},
    &cobra.Group{ID: "admin", Title: "Admin commands:"},
    &cobra.Group{ID: "info",  Title: "Info commands:"},
)

addTo := func(c *cobra.Command, group string) {
    c.GroupID = group
    root.AddCommand(c)
}

addTo(create.NewCmdCreate(f, nil), "core")
addTo(list.NewCmdList(f, nil),     "core")
addTo(doctor.NewCmdDoctor(f, nil), "info")
```

