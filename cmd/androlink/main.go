// AndroLink — Linux ↔ Android Bridge.
//
// One CLI for communication between a Linux workstation and multiple
// Android devices, over ADB (USB + wireless) and SSH transports, with
// file transfer, authorized command execution, log collection,
// health monitoring, scheduled tasks and a structured audit log.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/z3nGENZ/androlink/internal/adb"
	"github.com/z3nGENZ/androlink/internal/audit"
	"github.com/z3nGENZ/androlink/internal/config"
	"github.com/z3nGENZ/androlink/internal/controller"
	"github.com/z3nGENZ/androlink/internal/scheduler"
	sshtransport "github.com/z3nGENZ/androlink/internal/ssh"
	"github.com/z3nGENZ/androlink/internal/transfer"
	"github.com/z3nGENZ/androlink/internal/transport"
)

const version = "0.1.0"

type app struct {
	cfg  *config.Config
	ctrl *controller.Controller
	xfer *transfer.Engine
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}

func newApp(configPath string, yes bool) *app {
	cfg, err := config.Load(configPath)
	if err != nil {
		fail("config: %v", err)
	}
	log, err := audit.Open(cfg.AuditPath())
	if err != nil {
		fail("audit: %v", err)
	}
	ctrl := controller.New(log, adb.New(), sshtransport.New(cfg.SSHTargets))
	ctrl.AllowExec = yes || cfg.AllowExec
	ctrl.AllowedCommands = cfg.AllowedCommands
	a := &app{cfg: cfg, ctrl: ctrl}
	a.xfer = &transfer.Engine{
		Resolve: ctrl.Resolve,
		Log: func(device, action, detail, result string) {
			_ = log.Log(device, action, detail, result)
		},
	}
	return a
}

// pickDevices expands --all into every discovered online device id.
func (a *app) pickDevices(device string, all bool) []string {
	if !all {
		if device == "" {
			fail("specify --device DEVICE_ID (or --all)")
		}
		return []string{device}
	}
	devices, err := a.ctrl.Discover()
	if err != nil {
		fail("%v", err)
	}
	var ids []string
	for _, d := range devices {
		if d.State == transport.StateOnline {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		fail("no online devices found")
	}
	return ids
}

func usage() {
	fmt.Println(`AndroLink — Linux ↔ Android Bridge

Usage:
  androlink devices
  androlink connect --device ID | --wireless IP:PORT | --pair IP:PORT CODE
  androlink disconnect --device ID
  androlink info     [--device ID | --all]
  androlink exec     [--device ID | --all] --yes -- COMMAND [ARGS...]
  androlink files list --device ID [PATH]
  androlink files push --device ID LOCAL REMOTE
  androlink files pull --device ID REMOTE LOCAL
  androlink logs collect [--device ID | --all] [--out DIR]
  androlink health
  androlink tasks list | add --id ID --device ID --every SECS -- CMD... | remove --id ID | run-due
  androlink audit [--limit N]
  androlink version

Global flags: --config PATH`)
}

func main() {
	args := os.Args[1:]
	configPath := ""
	// pull out the global --config flag wherever it appears first
	for i, a := range args {
		if a == "--config" && i+1 < len(args) {
			configPath = args[i+1]
			args = append(args[:i], args[i+2:]...)
			break
		}
	}
	if len(args) == 0 {
		usage()
		return
	}
	cmd, rest := args[0], args[1:]

	switch cmd {
	case "version", "--version":
		fmt.Println("androlink", version)
	case "devices":
		a := newApp(configPath, false)
		devices, err := a.ctrl.Discover()
		if err != nil {
			fail("%v", err)
		}
		if len(devices) == 0 {
			fmt.Println("No devices found. Connect a phone over USB, or use wireless ADB.")
			return
		}
		fmt.Printf("%-22s %-6s %-10s %-9s %s\n", "DEVICE", "VIA", "STATE", "TRANSPORT", "MODEL")
		for _, d := range devices {
			fmt.Printf("%-22s %-6s %-10s %-9s %s\n", d.ID, d.Via, d.State, d.Transport, d.Model)
		}
	case "connect":
		fs := flag.NewFlagSet("connect", flag.ExitOnError)
		device := fs.String("device", "", "device id")
		wireless := fs.String("wireless", "", "wireless address ip:port")
		pair := fs.String("pair", "", "pairing address ip:port (with code as argument)")
		fs.Parse(rest)
		a := newApp(configPath, false)
		switch {
		case *pair != "" && fs.NArg() == 1:
			t := adb.New()
			if err := t.Pair(*pair, fs.Arg(0)); err != nil {
				fail("pair: %v", err)
			}
			fmt.Println("Paired with", *pair, "— now connect with the connection address from the phone.")
		case *wireless != "":
			if err := a.ctrl.Connect(*wireless); err != nil {
				fail("connect: %v", err)
			}
			fmt.Println("Connected to", *wireless)
		case *device != "":
			if _, err := a.ctrl.Discover(); err != nil {
				fail("%v", err)
			}
			if err := a.ctrl.Connect(*device); err != nil {
				fail("connect: %v", err)
			}
			fmt.Println("Connected:", *device)
		default:
			fail("use --device ID, --wireless IP:PORT, or --pair IP:PORT CODE")
		}
	case "disconnect":
		fs := flag.NewFlagSet("disconnect", flag.ExitOnError)
		device := fs.String("device", "", "device id")
		fs.Parse(rest)
		a := newApp(configPath, false)
		if _, err := a.ctrl.Discover(); err != nil {
			fail("%v", err)
		}
		if err := a.ctrl.Disconnect(*device); err != nil {
			fail("disconnect: %v", err)
		}
		fmt.Println("Disconnected:", *device)
	case "info":
		fs := flag.NewFlagSet("info", flag.ExitOnError)
		device := fs.String("device", "", "device id")
		all := fs.Bool("all", false, "all online devices")
		fs.Parse(rest)
		a := newApp(configPath, false)
		if _, err := a.ctrl.Discover(); err != nil {
			fail("%v", err)
		}
		for _, id := range a.pickDevices(*device, *all) {
			info, err := a.ctrl.Info(id)
			if err != nil {
				fmt.Printf("%s: %v\n", id, err)
				continue
			}
			enc, _ := json.MarshalIndent(info, "", "  ")
			fmt.Printf("%s:\n%s\n", id, enc)
		}
	case "exec":
		// split on -- : everything after is the device command
		sep := -1
		for i, a2 := range rest {
			if a2 == "--" {
				sep = i
				break
			}
		}
		if sep < 0 {
			fail("use: androlink exec [--device ID|--all] --yes -- COMMAND [ARGS...]")
		}
		fs := flag.NewFlagSet("exec", flag.ExitOnError)
		device := fs.String("device", "", "device id")
		all := fs.Bool("all", false, "all online devices")
		yes := fs.Bool("yes", false, "explicitly authorize command execution")
		fs.Parse(rest[:sep])
		argv := rest[sep+1:]
		if len(argv) == 0 {
			fail("no command given after --")
		}
		a := newApp(configPath, *yes)
		if _, err := a.ctrl.Discover(); err != nil {
			fail("%v", err)
		}
		for _, id := range a.pickDevices(*device, *all) {
			out, err := a.ctrl.Exec(id, argv...)
			if err != nil {
				fmt.Printf("%s: %v\n", id, err)
				continue
			}
			fmt.Printf("== %s ==\n%s", id, out)
			if !strings.HasSuffix(out, "\n") {
				fmt.Println()
			}
		}
	case "files":
		if len(rest) == 0 {
			fail("use: androlink files list|push|pull ...")
		}
		sub, subRest := rest[0], rest[1:]
		fs := flag.NewFlagSet("files", flag.ExitOnError)
		device := fs.String("device", "", "device id")
		fs.Parse(subRest)
		a := newApp(configPath, false)
		if _, err := a.ctrl.Discover(); err != nil {
			fail("%v", err)
		}
		switch sub {
		case "list":
			path := "/sdcard"
			if fs.NArg() > 0 {
				path = fs.Arg(0)
			}
			entries, err := a.xfer.List(*device, path)
			if err != nil {
				fail("list: %v", err)
			}
			for _, e := range entries {
				kind := "file"
				if e.IsDir {
					kind = "dir "
				}
				fmt.Printf("%s %10d  %s\n", kind, e.Size, e.Name)
			}
		case "push":
			if fs.NArg() != 2 {
				fail("use: files push --device ID LOCAL REMOTE")
			}
			if err := a.xfer.Push(*device, fs.Arg(0), fs.Arg(1)); err != nil {
				fail("push: %v", err)
			}
			fmt.Println("Pushed", fs.Arg(0), "->", fs.Arg(1))
		case "pull":
			if fs.NArg() != 2 {
				fail("use: files pull --device ID REMOTE LOCAL")
			}
			if err := a.xfer.Pull(*device, fs.Arg(0), fs.Arg(1)); err != nil {
				fail("pull: %v", err)
			}
			fmt.Println("Pulled", fs.Arg(0), "->", fs.Arg(1))
		default:
			fail("unknown files subcommand: %s", sub)
		}
	case "logs":
		if len(rest) == 0 || rest[0] != "collect" {
			fail("use: androlink logs collect [--device ID|--all] [--out DIR]")
		}
		fs := flag.NewFlagSet("logs", flag.ExitOnError)
		device := fs.String("device", "", "device id")
		all := fs.Bool("all", false, "all online devices")
		out := fs.String("out", "androlink-logs", "output directory")
		fs.Parse(rest[1:])
		a := newApp(configPath, false)
		if _, err := a.ctrl.Discover(); err != nil {
			fail("%v", err)
		}
		for _, id := range a.pickDevices(*device, *all) {
			path, err := a.xfer.CollectLogs(id, *out)
			if err != nil {
				fmt.Printf("%s: %v\n", id, err)
				continue
			}
			fmt.Println("Logs saved:", path)
		}
	case "health":
		a := newApp(configPath, false)
		health := a.ctrl.Health()
		if len(health) == 0 {
			fmt.Println("No devices known.")
			return
		}
		for id, ok := range health {
			state := "unhealthy/offline"
			if ok {
				state = "healthy"
			}
			fmt.Printf("%-24s %s\n", id, state)
		}
	case "tasks":
		if len(rest) == 0 {
			fail("use: androlink tasks list|add|remove|run-due")
		}
		sub, subRest := rest[0], rest[1:]
		a := newApp(configPath, true) // scheduled tasks run pre-authorized by their creation
		store, err := scheduler.Load(a.cfg.TasksPath())
		if err != nil {
			fail("tasks: %v", err)
		}
		switch sub {
		case "list":
			tasks := store.List()
			if len(tasks) == 0 {
				fmt.Println("No scheduled tasks.")
				return
			}
			for _, t := range tasks {
				fmt.Printf("%-16s device=%s every=%ds runs=%d cmd=%s\n",
					t.ID, t.DeviceID, t.EverySecs, t.RunCount, strings.Join(t.Argv, " "))
			}
		case "add":
			sep := -1
			for i, a2 := range subRest {
				if a2 == "--" {
					sep = i
					break
				}
			}
			if sep < 0 {
				fail("use: tasks add --id ID --device ID --every SECS -- COMMAND...")
			}
			fs := flag.NewFlagSet("tasks add", flag.ExitOnError)
			id := fs.String("id", "", "task id")
			device := fs.String("device", "", "device id")
			every := fs.Int("every", 3600, "interval in seconds")
			fs.Parse(subRest[:sep])
			argv := subRest[sep+1:]
			if *id == "" || *device == "" || len(argv) == 0 {
				fail("tasks add needs --id, --device, --every and a command after --")
			}
			store.Add(&scheduler.Task{ID: *id, DeviceID: *device, Argv: argv, EverySecs: *every, Enabled: true})
			if err := store.Save(); err != nil {
				fail("tasks: %v", err)
			}
			fmt.Println("Task added:", *id)
		case "remove":
			fs := flag.NewFlagSet("tasks remove", flag.ExitOnError)
			id := fs.String("id", "", "task id")
			fs.Parse(subRest)
			if !store.Remove(*id) {
				fail("no such task: %s", *id)
			}
			if err := store.Save(); err != nil {
				fail("tasks: %v", err)
			}
			fmt.Println("Task removed:", *id)
		case "run-due":
			if _, err := a.ctrl.Discover(); err != nil {
				fail("%v", err)
			}
			runner := &scheduler.Runner{Store: store, Exec: a.ctrl.Exec}
			ran, errs := runner.RunDue(time.Now())
			for _, id := range ran {
				fmt.Println("Ran task:", id)
			}
			for id, err := range errs {
				fmt.Printf("Task %s failed: %v\n", id, err)
			}
			if len(ran) == 0 && len(errs) == 0 {
				fmt.Println("No tasks due.")
			}
		default:
			fail("unknown tasks subcommand: %s", sub)
		}
	case "audit":
		fs := flag.NewFlagSet("audit", flag.ExitOnError)
		limit := fs.Int("limit", 20, "number of events")
		fs.Parse(rest)
		a := newApp(configPath, false)
		events, err := a.ctrl.AuditRecent(*limit)
		if err != nil {
			fail("audit: %v", err)
		}
		for _, e := range events {
			fmt.Printf("%s  %-18s %-14s %s [%s]\n",
				e.Time.Format("2006-01-02 15:04:05"), e.Device, e.Action, e.Detail, e.Result)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", cmd)
		usage()
		os.Exit(2)
	}
}
