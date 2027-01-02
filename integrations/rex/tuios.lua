-- tuios for Rex: actions in Rex's command palette, and optional keys, that
-- drive the tuios session shown in the focused Rex pane. The actions are the
-- rows of tuios's own command palette and the person's own [[actions]], read
-- from tuios actions --json each time Rex loads its config.
--
-- Put this file where Rex's init.lua can require it (next to init.lua), then:
--
--   require("tuios").setup{}
--
-- See README.md in this folder for the options and the keys.
--
-- Rex runs Lua 5.1. This file uses nothing newer.

local M = {}

-- M.version is the version of this file. tuios integration status compares it
-- with the one the installed tuios ships.
M.version = 17

-- The Rex block kind that runs a terminal.
local TERMINAL = "com.superlogical.terminal"

-- The default options of setup.
local defaults = {
  -- The tuios program. A name without a slash is looked up in PATH, then in
  -- the folders tuios is installed to (see install_dirs).
  bin = "tuios",
  -- The agent start_agent starts when the action gets no harness.
  harness = "claude",
  -- Keys to bind, by action name. Empty by default: Rex's own keys stay
  -- as they are until you choose some. "suggested" binds M.suggested_keys,
  -- and a table with suggested = true binds them with your own on top.
  keys = {},
}

-- M.mode is the Rex key mode the suggested keys live in, and M.mode_key
-- the one key that enters it. ctrl+cmd+t holds cmd, which a Mac never sends
-- to a program in a terminal, so no key of tuios's or a shell's is taken.
-- It is not a key of Rex for Mac's own (its Mac Actions page) or a macOS
-- shortcut. The mode is entered once: it leaves after one tuios key, and
-- Escape leaves it too. It is exclusive, so a key it does not bind does
-- nothing, and nothing is typed into the terminal by mistake.
M.mode = "tuios"
M.mode_key = "ctrl+cmd+t"

-- M.suggested_keys is the key set setup{ keys = "suggested" } binds, each
-- inside M.mode: one letter after M.mode_key.
M.suggested_keys = {
  tuios_inbox = M.mode .. "/a",
  tuios_next = M.mode .. "/j",
  tuios_goto_picker = M.mode .. "/g",
  tuios_mail = M.mode .. "/m",
  tuios_start_agent = M.mode .. "/n",
  tuios_answer = M.mode .. "/r",
  tuios_switch_session = M.mode .. "/s",
}

-- M.keys_of turns the keys option into the keys to bind, by action name:
-- "suggested" is M.suggested_keys; a table is itself, on top of
-- M.suggested_keys when it holds suggested = true. An action given false is
-- left unbound, so a person can drop one suggested key. The second result
-- is the key that enters M.mode, or nil: M.mode_key with the suggested
-- keys, else the table's mode entry (false for none).
function M.keys_of(keys)
  local out = {}
  local mode_key
  local function copy(from)
    for name, key in pairs(from) do
      if name ~= "suggested" and name ~= "mode" and name ~= "prefix" then
        out[name] = key
      end
    end
  end
  if keys == "suggested" then
    copy(M.suggested_keys)
    mode_key = M.mode_key
  elseif keys == "prefix" then
    mode_key = M.mode_key
  elseif type(keys) == "table" then
    if keys.suggested == true then
      copy(M.suggested_keys)
      mode_key = M.mode_key
    end
    if keys.prefix == true then
      mode_key = M.mode_key
    end
    if keys.mode ~= nil then
      mode_key = keys.mode
    end
    copy(keys)
  end
  for name, key in pairs(out) do
    if type(key) ~= "string" or key == "" then
      out[name] = nil
    end
  end
  if type(mode_key) ~= "string" or mode_key == "" then
    mode_key = nil
  end
  return out, mode_key
end

local opts = {}

-- M.env is how program reads the environment and the file system. The test
-- replaces it with a stub.
M.env = {
  getenv = os.getenv,
  -- hostname is the name of the machine the Rex server runs on.
  hostname = function()
    local ok, r = pcall(rex.exec, { "uname", "-n" }, { timeout = 5 })
    return ok and type(r) == "table" and (r.stdout or ""):match("^%s*(%S+)") or nil
  end,
  -- exists says whether a file is there and can be read.
  exists = function(path)
    local f = io.open(path, "r")
    if f == nil then
      return false
    end
    f:close()
    return true
  end,
}

-- local_host says whether host, from a file:// URL, names this machine.
local hostname
local function local_host(host)
  host = host:lower()
  if host == "" or host == "localhost" then
    return true
  end
  if hostname == nil then
    hostname = (M.env.hostname() or ""):lower()
  end
  return hostname ~= "" and (host == hostname or host:match("^[^.]*") == hostname:match("^[^.]*"))
end

-- M.local_dir is the folder dir names on this machine, or nil. dir is a path,
-- or a file:// URL as a shell reports its folder with OSC 7 and Rex gives it
-- back as a block's pwd: percent-encoded, with the host the shell runs on. A
-- URL of another host, such as a shell over ssh, names no folder here.
function M.local_dir(dir)
  if type(dir) ~= "string" or dir == "" then
    return nil
  end
  local host, path = dir:match("^[Ff][Ii][Ll][Ee]://([^/]*)(/.*)$")
  if path == nil then
    if dir:match("^%a[%w+.-]*://") then
      return nil
    end
    return dir
  end
  if not local_host((host:gsub(":%d+$", ""))) then
    return nil
  end
  path = path:gsub("%%(%x%x)", function(h)
    return string.char(tonumber(h, 16))
  end)
  if path:find("[%z\1-\31\127]") then
    return nil
  end
  -- A native Windows shell reports file://HOST/C:/x.
  if path:match("^/%a:") then
    path = path:sub(2)
  end
  return path
end

-- install_dirs are the folders tuios is installed to, in the order program
-- looks in them: scripts/install.sh, Homebrew on Apple silicon and on Intel,
-- go install, and Nix. Rex's server starts from the app, so its PATH often
-- has none of the folders a login shell adds.
local function install_dirs()
  local home = M.env.getenv("HOME") or ""
  local dirs = {}
  local function add(d)
    if d ~= nil and d ~= "" then
      dirs[#dirs + 1] = d
    end
  end
  if home ~= "" then
    add(home .. "/.local/bin")
  end
  add("/opt/homebrew/bin")
  add("/usr/local/bin")
  add(M.env.getenv("GOBIN"))
  local gopath = M.env.getenv("GOPATH")
  if gopath ~= nil and gopath ~= "" then
    add(gopath:match("^[^:]+") .. "/bin")
  end
  if home ~= "" then
    add(home .. "/go/bin")
    add(home .. "/.nix-profile/bin")
  end
  add("/etc/profiles/per-user/" .. (M.env.getenv("USER") or "") .. "/bin")
  add("/nix/var/nix/profiles/default/bin")
  add("/run/current-system/sw/bin")
  return dirs
end

-- M.program returns the tuios program to run: bin as given when it has a
-- slash, else the first folder in PATH and then in install_dirs that holds
-- it. When none does it raises an error that names the fix.
function M.program()
  local bin = opts.bin
  if bin:find("/", 1, true) then
    return bin
  end
  local looked = {}
  for d in (M.env.getenv("PATH") or ""):gmatch("[^:]+") do
    if M.env.exists(d .. "/" .. bin) then
      return d .. "/" .. bin
    end
  end
  for _, d in ipairs(install_dirs()) do
    looked[#looked + 1] = d
    if M.env.exists(d .. "/" .. bin) then
      return d .. "/" .. bin
    end
  end
  error(bin .. " is not in Rex's PATH or in " .. table.concat(looked, ", ")
    .. ". Give its full path in init.lua: require(\"tuios\").setup{ bin = \"/full/path/tuios\" }."
    .. " Run 'command -v tuios' in a shell to find it.", 0)
end

-- run runs the tuios CLI with args and returns its result, or raises an
-- error with what it printed.
local function run(args)
  local argv = { M.program() }
  for _, a in ipairs(args) do
    argv[#argv + 1] = a
  end
  local r, err = rex.exec(argv, { timeout = 20 })
  if r == nil then
    error("tuios did not run: " .. tostring(err), 0)
  end
  if not r.ok then
    local why = r.stderr
    if why == nil or why == "" then
      why = r.stdout
    end
    error("tuios " .. args[1] .. " failed: " .. tostring(why), 0)
  end
  return r
end

-- foreground returns the pid of the focused block's foreground process, or
-- nil when the block is not a terminal.
local function foreground(ctx)
  local p = rex.block.call(TERMINAL, "process", { block_id = ctx.block_id })
  if p == nil or p.foreground == nil then
    return nil
  end
  return p.foreground.pid
end

-- M.ps_table reads every process from ps once: the command of each pid and
-- the children of each pid. A block's own process can be a wrapper: Rex for
-- Mac starts the program of a block through /usr/bin/login, so the block's
-- process is login, and tuios runs under it.
function M.ps_table()
  local ok, r = pcall(rex.exec, { "ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "command=" }, { timeout = 5 })
  local commands, kids = {}, {}
  for line in ((ok and type(r) == "table" and r.ok and r.stdout) or ""):gmatch("[^\n]+") do
    local pid, ppid, command = line:match("^%s*(%d+)%s+(%d+)%s*(.*)$")
    if pid ~= nil then
      pid, ppid = tonumber(pid), tonumber(ppid)
      commands[pid] = command
      kids[ppid] = kids[ppid] or {}
      table.insert(kids[ppid], pid)
    end
  end
  return { commands = commands, kids = kids }
end

-- M.process_tree returns the processes under the process root, root
-- first, each as { pid, command }. ps is the M.ps_table to read, else it
-- runs ps.
function M.process_tree(root, ps)
  ps = ps or M.ps_table()
  local commands, kids = ps.commands, ps.kids
  local out, queue, seen = {}, { root }, {}
  while #queue > 0 do
    local p = table.remove(queue, 1)
    if p ~= nil and not seen[p] and (commands[p] ~= nil or p == root) then
      seen[p] = true
      out[#out + 1] = { pid = p, command = commands[p] or "" }
      for _, k in ipairs(kids[p] or {}) do
        queue[#queue + 1] = k
      end
    end
  end
  return out
end

-- block_processes returns the processes of a block: its own process and
-- every process under it.
local function block_processes(block_id, ps)
  local p = rex.block.call(TERMINAL, "process", { block_id = block_id })
  local root = type(p) == "table" and type(p.child) == "table" and p.child.pid or nil
  if root == nil then
    return {}
  end
  return M.process_tree(root, ps)
end

-- M.pane_view_pid returns the pid of the tuios pane-view that runs in a
-- block, or nil. It looks at the block's own process and every process
-- under it, so a wrapper such as login between Rex and tuios does not hide
-- it.
function M.pane_view_pid(block_id)
  for _, p in ipairs(block_processes(block_id)) do
    if (" " .. p.command .. " "):find(" pane%-view ") then
      return p.pid
    end
  end
  return nil
end

-- M.client_of returns the tuios client in the focused block, as tuios
-- list-clients gives it, or nil and why not. The client is the block's
-- foreground process, so its pid is in tuios list-clients with the session
-- it shows. When a wrapper such as login is the foreground process, the
-- client is a process under the block's own process. A block that runs
-- ssh, or a shell, shows no local tuios client.
function M.client_of(ctx)
  local pid = foreground(ctx)
  if pid == nil then
    return nil, "the focused pane is not a terminal"
  end
  local r = run({ "list-clients", "--json" })
  local clients = rex.json.decode(r.stdout)
  if type(clients) ~= "table" then
    return nil, "tuios list-clients gave no list"
  end
  local by_pid = {}
  for _, c in ipairs(clients) do
    if type(c.session) == "string" and c.session ~= "" then
      if c.pid == pid then
        return c
      end
      by_pid[c.pid] = c
    end
  end
  if next(by_pid) ~= nil then
    for _, p in ipairs(block_processes(ctx.block_id)) do
      if by_pid[p.pid] ~= nil then
        return by_pid[p.pid]
      end
    end
  end
  return nil, "The focused Rex pane does not show a tuios session on this machine. Focus a pane that runs tuios, or run tuios in it."
end

-- M.session_of returns the name of the tuios session that the client in the
-- focused block shows, else the session of the pane that pane-view shows in
-- it, or nil and why not.
function M.session_of(ctx)
  local c, why = M.client_of(ctx)
  if c ~= nil then
    return c.session
  end
  local s = M.viewed_session(ctx.block_id)
  if s ~= nil then
    return s
  end
  return nil, why
end

-- shown_by_client says whether a tuios client on this machine shows the
-- session, so tuios run-command has a client to run an action in.
local function shown_by_client(session)
  local ok, r = pcall(run, { "list-clients", "--json" })
  local dok, clients = pcall(rex.json.decode, ok and r.stdout or "")
  for _, c in ipairs(dok and type(clients) == "table" and clients or {}) do
    if type(c) == "table" and c.session == session then
      return true
    end
  end
  return false
end

-- session_or_error is session_of for an action: it raises the reason.
local function session_or_error(ctx)
  local s, why = M.session_of(ctx)
  if s == nil then
    error(why, 0)
  end
  return s
end

-- M.native is what Rex does for a tuios key action in a block that shows a
-- tuios pane with pane-view. No tuios client runs there, and Rex owns the
-- block's layout, scrollback and copy mode. A string is a Rex app action, run
-- with rex.client.queue. A function is run as the action. The functions are
-- added below, next to the actions they call.
M.native = {
  prefix_fullscreen = "pane.zoom",
  toggle_zoom = "pane.zoom",
  prefix_selection = "pane.copy_mode.enter",
  prefix_scrollback = "pane.copy_mode.enter",
  close_window = "pane.close",
  equalize_splits = "pane.balance",
  focus_up = "pane.focus.up",
  focus_down = "pane.focus.down",
  terminal_focus_left = "pane.focus.left",
  terminal_focus_right = "pane.focus.right",
  prefix_next_window = "pane.focus_next",
  prefix_prev_window = "pane.focus_previous",
  swap_up = "pane.move.up",
  swap_down = "pane.move.down",
  swap_left = "pane.move.left",
  swap_right = "pane.move.right",
  prefix_rename_window = "pane.rename",
  window_prefix_rename = "pane.rename",
  window_prefix_float = "pane.float",
}

-- app_asked says whether a Rex app asked for the action, so rex.client.queue
-- has an app to run an app action such as pane.zoom. rex do is a client of
-- kind cli, which runs no app action. When Rex cannot list its clients, the
-- action goes on as if an app asked.
local function app_asked(ctx)
  if type(ctx.client_id) ~= "string" or ctx.client_id == "" then
    return false
  end
  local ok, list = pcall(rex.call, "client.list")
  for _, c in ipairs(ok and type(list) == "table" and type(list.clients) == "table" and list.clients or {}) do
    if type(c) == "table" and c.client_id == ctx.client_id then
      return not (type(c.info) == "table" and c.info.kind == "cli")
    end
  end
  return true
end

-- key_action runs a tuios key action for the focused block. In a block that
-- shows a tuios pane with pane-view, an action Rex has its own form of
-- (M.native) runs in Rex. Otherwise the tuios client that shows the session
-- runs it, as its key would.
local function key_action(ctx, name)
  local native = M.native[name]
  local block = type(ctx.block_id) == "string" and ctx.block_id ~= "" and ctx.block_id or nil
  if native ~= nil and block ~= nil and M.pane_view_pid(block) ~= nil then
    if type(native) == "function" then
      return native(ctx)
    end
    local why
    if not app_asked(ctx) then
      why = "no Rex app asked for the action. Run it from a Rex app, or give rex do the app with -C."
    else
      local ok, err = pcall(rex.client.queue, native)
      why = not ok and tostring(err) or nil
    end
    if why ~= nil then
      error("This block shows a tuios pane, so Rex runs " .. native .. " for " .. name .. ", but " .. why, 0)
    end
    return { rex_action = native }
  end
  local s = session_or_error(ctx)
  if not shown_by_client(s) then
    error("This action runs in a tuios client, and no tuios client shows the session " .. s
      .. ". Run tuios attach -s " .. s .. " in a Rex block, then run this action again.", 0)
  end
  run({ "run-command", "-s", s, "Action", name })
  return { session = s }
end

-- client_action is the run of the Rex action for one tuios action.
local function client_action(name)
  return function(ctx, args)
    return key_action(ctx, name)
  end
end

-- fallback are the actions Rex gets when tuios cannot list its own: a tuios
-- older than this file, or none found. Each is a tuios action name and its
-- palette row.
local fallback = {
  { name = "goto_picker", title = "Go to: an agent, session, workspace or pane", category = "Session" },
  { name = "prefix_inbox", title = "Agents: what needs you", category = "Agents" },
  { name = "prefix_mail", title = "Agents: mail for you", category = "Agents" },
  { name = "prefix_next_attention", title = "Agents: go to the oldest waiting", category = "Agents" },
}

-- renamed maps the Rex names of version 2 of this file to the names the list
-- gives the same actions, so a key bound to an old name still binds.
M.renamed = {
  tuios_agents = "tuios_prefix_inbox",
  tuios_next_waiting = "tuios_prefix_next_attention",
}

-- The words title_case leaves in lower case inside a title.
local small = {
  a = true, an = true, the = true, of = true, to = true, on = true, ["in"] = true, ["or"] = true,
  ["and"] = true, ["for"] = true, with = true, by = true, at = true, from = true, as = true, tuios = true,
}

-- M.title_case turns a tuios palette row ("Agents: what needs you") into a
-- title in the style of Rex's own ("Agents: What Needs You"). The first word,
-- and a word next to a colon, is always capitalised.
function M.title_case(s)
  return (s:gsub("()(%a[%w']*)", function(pos, w)
    local first = pos == 1 or s:sub(pos - 2, pos - 1) == ": " or s:sub(pos + #w, pos + #w) == ":"
    if (small[w:lower()] and not first) or w == "tuios" then
      return w
    end
    return w:sub(1, 1):upper() .. w:sub(2)
  end))
end

-- M.list asks tuios for its actions. It returns the decoded answer of tuios
-- actions --json, or nil and why not. It never raises, since setup runs at
-- Rex's config load and an error there would cost the person every line of
-- their init.lua.
function M.list()
  local ok, prog = pcall(M.program)
  if not ok then
    return nil, tostring(prog)
  end
  local rok, r, err = pcall(rex.exec, { prog, "actions", "--json" }, { timeout = 5 })
  if not rok then
    return nil, "tuios did not run: " .. tostring(r)
  end
  if r == nil then
    return nil, "tuios did not run: " .. tostring(err)
  end
  if not r.ok then
    local why = r.stderr
    if why == nil or why == "" then
      why = r.stdout
    end
    return nil, prog .. " actions --json failed, so that tuios is older than this tuios.lua. Update tuios, then run tuios integration install rex. It said: "
      .. tostring(why):gsub("%s+$", "")
  end
  local dok, list = pcall(rex.json.decode, r.stdout or "")
  if not dok or type(list) ~= "table" or type(list.actions) ~= "table" then
    return nil, prog .. " actions --json gave no list of actions"
  end
  return list
end

-- signature is the names of a list of actions, sorted, so tuios_check can
-- tell whether the list Rex loaded is the one tuios gives now.
local function signature(actions)
  local names = {}
  for _, a in ipairs(actions) do
    if type(a) == "table" and type(a.name) == "string" then
      names[#names + 1] = a.name
    end
  end
  table.sort(names)
  return table.concat(names, " ")
end

-- loaded is what setup read: the list's signature, how many actions it
-- defined from it, why it fell back, and the keys it could not bind.
local loaded = {}

-- start_args is the form of tuios_start_agent: a JSON Schema, with the
-- harnesses tuios knows as the choices for harness.
local function start_args(harnesses)
  local harness = { type = "string", description = "The agent to start, as you type it at a shell. Without it: Rex asks, else " .. tostring(opts.harness) .. "." }
  local names = {}
  for _, h in ipairs(harnesses or {}) do
    if type(h) == "table" and type(h.command) == "string" and h.command ~= "" then
      names[#names + 1] = h.command
    end
  end
  if #names > 0 then
    harness.enum = names
  end
  return {
    type = "object",
    properties = {
      harness = harness,
      name = { type = "string", description = "The pane's name, which list-agents shows and -w takes." },
      prompt = { type = "string", description = "The first prompt, typed once the agent is ready." },
      folder = { type = "string", description = "The folder to start in. Without it: Rex asks, else the focused tuios pane's folder." },
      machine = { type = "string", description = "A machine of tuios's [hosts] table to start it on." },
    },
  }
end

-- filled reports whether a form field was given.
local function filled(v)
  return v ~= nil and v ~= ""
end

-- answer_kinds are the Inbox kinds tuios_answer offers: a prompt on a pane
-- that respond can answer. Mail, finished turns and the rest have no prompt.
local answer_kinds = { "approval", "plan", "question" }

-- kind_icon is the rex.ui icon of an Inbox kind.
local kind_icon = { approval = "terminal", plan = "document", question = "person" }

-- M.no_answer is what each no-answer reason of rex.ui.input and rex.ui.pick
-- tells the person. cancelled is not here: the person closed the question,
-- so the action stops and says nothing.
M.no_answer = {
  timeout = "Nobody answered the question in time.",
  no_client = "No Rex app is connected to show the question.",
  unsupported = "No connected Rex app can show a question. Update the Rex app.",
  busy = "Each Rex app already shows another question. Answer that one, then run this again.",
  failed = "Rex could not show the question.",
}

-- unanswered raises the message for a no-answer reason, with the reason in
-- brackets so a script can tell them apart. how names the args that skip the
-- question, for a run with nobody there.
local function unanswered(why, detail, how)
  local msg = M.no_answer[why] or ("Rex gave no answer: " .. tostring(why) .. ".")
  if why == "failed" and detail ~= nil and detail ~= "" then
    msg = msg .. " " .. tostring(detail)
  end
  if how ~= nil and why ~= "busy" then
    msg = msg .. " " .. how
  end
  error(msg .. " (" .. tostring(why) .. ")", 0)
end

-- one_line keeps text from another program to one short line for a title.
local function one_line(s, n)
  s = tostring(s or ""):gsub("[%c]+", " "):gsub("^%s+", ""):gsub("%s+$", "")
  if #s > n then
    s = s:sub(1, n - 3) .. "..."
  end
  return s
end

-- waited says how long ago since, in unix nanoseconds, was: "3m", "2h".
function M.waited(since, now)
  local s = math.max(0, (now or os.time()) - math.floor((tonumber(since) or 0) / 1e9))
  if s < 60 then
    return s .. "s"
  elseif s < 3600 then
    return math.floor(s / 60) .. "m"
  elseif s < 86400 then
    return math.floor(s / 3600) .. "h"
  end
  return math.floor(s / 86400) .. "d"
end

-- json_call runs a tuios command that takes --json and returns its decoded
-- answer. A failure raises tuios's own error line: with --json tuios prints
-- it as the error field on stdout.
local function json_call(argv, o)
  local full = { M.program() }
  for _, a in ipairs(argv) do
    full[#full + 1] = a
  end
  local r, err = rex.exec(full, { timeout = o and o.timeout or 20, cwd = o and o.cwd or nil })
  if r == nil then
    error("tuios did not run: " .. tostring(err), 0)
  end
  local ok, v = pcall(rex.json.decode, r.stdout or "")
  if not r.ok then
    local why = ok and type(v) == "table" and type(v.error) == "string" and v.error or r.stderr
    if why == nil or why == "" then
      why = r.stdout
    end
    error((tostring(why):gsub("%s+$", "")), 0)
  end
  if not ok or type(v) ~= "table" then
    error("tuios " .. argv[1] .. " gave no JSON.", 0)
  end
  return v
end

-- M.viewed_pane returns the session and the window id of the pane that
-- tuios pane-view shows in a block, or nil. pane-view tells tuios its
-- REX_BLOCK, and an owned pane-view also writes a resume record.
function M.viewed_pane(block_id)
  if not filled(block_id) then
    return nil
  end
  local ok, listing = pcall(json_call, { "list-windows", "--all", "--json" })
  for _, p in ipairs(ok and type(listing.panes) == "table" and listing.panes or {}) do
    for _, b in ipairs(type(p) == "table" and type(p.rex_blocks) == "table" and p.rex_blocks or {}) do
      if b == block_id and not filled(p.host) then
        return p.session, p.window_id
      end
    end
  end
  local rok, records = pcall(rex.block.call, TERMINAL, "program_resume_records", { block_id = block_id })
  if rok then
    return M.owned_pane(records)
  end
  return nil
end

-- M.viewed_session returns the tuios session of the pane that tuios
-- pane-view shows in a block, or nil.
function M.viewed_session(block_id)
  return (M.viewed_pane(block_id))
end

-- prompt_target is the -w and -s of a waiting item: HOST:SESSION:WINDOW for
-- an item of a linked machine, else the window and its session.
local function prompt_target(item)
  if type(item.host) == "string" and item.host ~= "" then
    return { "-w", item.host .. ":" .. item.session .. ":" .. item.window }
  end
  if type(item.session) == "string" and item.session ~= "" then
    return { "-w", item.window, "-s", item.session }
  end
  return { "-w", item.window }
end

-- with appends the items of more to argv.
local function with(argv, more)
  for _, a in ipairs(more) do
    argv[#argv + 1] = a
  end
  return argv
end

-- M.waiting lists the agents that wait on an answer, oldest first, from
-- tuios list-attention.
function M.waiting()
  local argv = { "list-attention", "--json" }
  for _, k in ipairs(answer_kinds) do
    argv[#argv + 1] = "--kind"
    argv[#argv + 1] = k
  end
  local list = json_call(argv)
  local out = {}
  for _, it in ipairs(type(list.items) == "table" and list.items or {}) do
    if type(it) == "table" and type(it.window) == "string" and it.window ~= "" then
      out[#out + 1] = it
    end
  end
  return out
end

-- M.answer_choices turns a peek into rex.ui.pick items, each id an answer:
-- the numbered options as the prompt shows them when it takes a number,
-- else allow, allow always and deny, then a typed answer when it takes one.
function M.answer_choices(peek)
  local offers = {}
  for _, a in ipairs(type(peek.actions) == "table" and peek.actions or {}) do
    offers[a] = true
  end
  local items = {}
  local options = type(peek.options) == "table" and peek.options or {}
  if offers.choose and #options > 0 then
    for _, o in ipairs(options) do
      items[#items + 1] = { id = "choose:" .. tostring(o.n), title = one_line(o.label, 80), detail = tostring(o.n) }
    end
  else
    if offers.approve then
      items[#items + 1] = { id = "approve", title = "Allow" }
    end
    if offers.approve_always then
      items[#items + 1] = { id = "approve_always", title = "Allow always" }
    end
    if offers.deny then
      items[#items + 1] = { id = "deny", title = "Deny" }
    end
  end
  if offers.text then
    items[#items + 1] = { id = "text", title = "Type an answer", icon = "plus" }
  end
  return items
end

-- answer_how is the hint for a run with nobody there to answer.
local answer_how = "Give the answer as args: window, answer and prompt_id (from tuios peek-prompt --json)."

-- answer is tuios_answer: pick an agent that waits, read its prompt, pick an
-- answer, and send it with tuios respond. It answers only what the person
-- picked: the answer goes with the prompt id of the prompt it showed, so
-- tuios refuses it when the prompt changed in between. With args it asks
-- only what they leave out, and an answer in args needs its prompt_id.
local function answer(ctx, args)
  args = args or {}
  if filled(args.answer) and not (filled(args.window) and filled(args.prompt_id)) then
    error("An answer in args needs the window and the prompt_id that tuios peek-prompt --json prints.", 0)
  end
  local item
  if filled(args.window) then
    item = { window = args.window, session = args.session }
    if args.window:find(":", 1, true) then
      item.session = nil
    end
  else
    local waiting = M.waiting()
    if #waiting == 0 then
      error("No agent waits for an answer.", 0)
    end
    local items = {}
    for i, it in ipairs(waiting) do
      local where = it.session or ""
      if type(it.host) == "string" and it.host ~= "" then
        where = it.host .. ":" .. where
      end
      items[#items + 1] = {
        id = tostring(i),
        title = one_line(it.name ~= nil and it.name ~= "" and it.name or it.window, 60),
        subtitle = one_line(it.summary, 120),
        icon = kind_icon[it.kind],
        detail = where .. "  " .. M.waited(it.since),
      }
    end
    local id, why, detail = rex.ui.pick{
      title = "Answer an agent",
      placeholder = "Filter the agents that wait",
      confirm = "Read the prompt",
      items = items,
    }
    if id == nil then
      if why == "cancelled" then
        return { answered = false, reason = why }
      end
      unanswered(why, detail, answer_how)
    end
    item = waiting[tonumber(id)]
  end
  local target = prompt_target(item)
  local peek = json_call(with({ "peek-prompt", "--json" }, target))
  local who = one_line(peek.name ~= nil and peek.name ~= "" and peek.name or item.window, 40)
  if peek.blocked ~= true then
    error(who .. " no longer waits for an answer. Its state is " .. tostring(peek.state) .. ".", 0)
  end
  if peek.found ~= true or peek.answerable ~= true then
    error(who .. ": " .. one_line(peek.reason, 160) .. ". Answer it in tuios.", 0)
  end
  local action, value, prompt_id = args.answer, args.value, peek.prompt_id
  if filled(action) then
    prompt_id = args.prompt_id
  else
    local question = who .. ": " .. one_line(peek.message ~= "" and peek.message or peek.kind, 100)
    local id, why, detail = rex.ui.pick{
      title = question,
      placeholder = "Filter the answers",
      confirm = "Send",
      items = M.answer_choices(peek),
    }
    if id == nil then
      if why == "cancelled" then
        return { answered = false, reason = why }
      end
      unanswered(why, detail, answer_how)
    end
    if id == "text" then
      local text
      text, why, detail = rex.ui.input{ title = question, placeholder = "Your answer", confirm = "Send" }
      if text == nil then
        if why == "cancelled" then
          return { answered = false, reason = why }
        end
        unanswered(why, detail, answer_how)
      end
      if text == "" then
        return { answered = false, reason = "empty" }
      end
      action, value = "text", text
    else
      action, value = id:match("^(choose):(%d+)$")
      if action == nil then
        action = id
      end
    end
  end
  local argv = { "respond", action }
  if filled(value) then
    argv[#argv + 1] = value
  end
  with(argv, target)
  with(argv, { "--prompt-id", prompt_id, "--json" })
  local ok, res = pcall(json_call, argv)
  if not ok then
    local why = tostring(res)
    if why:find("respond is for the person", 1, true) then
      error("tuios takes answers from Rex only with respond_from_shell = true under [daemon] in tuios's config.toml. Nothing was sent.", 0)
    end
    error(why, 0)
  end
  return { answered = true, window = peek.window, sent = res.sent, state = res.state }
end

-- answer_args is the form of tuios_answer. Each field skips the question
-- that would ask it.
local answer_args = {
  type = "object",
  properties = {
    window = { type = "string", description = "The waiting pane, by name or ID, or HOST:SESSION:WINDOW." },
    session = { type = "string", description = "The pane's session." },
    answer = { type = "string", enum = { "approve", "approve_always", "deny", "choose", "text" }, description = "The answer. Needs window and prompt_id." },
    value = { type = "string", description = "The option number for choose, or the text for text." },
    prompt_id = { type = "string", description = "The prompt id tuios peek-prompt --json prints. tuios refuses the answer when the prompt changed." },
  },
}

-- start_how is the hint for a run of Start an Agent with nobody there.
local start_how = "Give the fields as args: harness, folder, machine and prompt."

-- home_path writes a path under HOME as ~/..., for a short line.
local function home_path(p)
  local home = M.env.getenv("HOME") or ""
  if home ~= "" and p:sub(1, #home) == home and (#p == #home or p:sub(#home + 1, #home + 1) == "/") then
    return "~" .. p:sub(#home + 1)
  end
  return p
end

-- expand_home turns a typed ~ or ~/... into a path under HOME, as a shell
-- would, since start-agent takes the folder as it is.
local function expand_home(p)
  local home = M.env.getenv("HOME") or ""
  if home ~= "" and (p == "~" or p:sub(1, 2) == "~/") then
    return home .. p:sub(2)
  end
  return p
end

-- M.harness_items are the rex.ui.pick items for the harnesses tuios knows,
-- the default first.
function M.harness_items(harnesses, default)
  local items, seen = {}, {}
  local function add(command, name)
    if type(command) == "string" and command ~= "" and not seen[command] then
      seen[command] = true
      items[#items + 1] = { id = command, title = name ~= nil and name ~= "" and name or command, subtitle = command, icon = "terminal" }
    end
  end
  for _, h in ipairs(harnesses or {}) do
    if type(h) == "table" and h.command == default then
      add(h.command, h.name)
    end
  end
  add(default, nil)
  for _, h in ipairs(harnesses or {}) do
    if type(h) == "table" then
      add(h.command, h.name)
    end
  end
  return items
end

-- M.folder_items are the rex.ui.pick items for the folders the session's
-- panes are in: the focused pane's first, then each other once.
function M.folder_items(windows)
  local items, seen = {}, {}
  local list = type(windows) == "table" and type(windows.windows) == "table" and windows.windows or {}
  local function add(w, detail)
    local cwd = type(w) == "table" and w.cwd or nil
    if type(cwd) == "string" and cwd ~= "" and not seen[cwd] then
      seen[cwd] = true
      local short = home_path(cwd)
      items[#items + 1] = { id = cwd, title = short:match("([^/]+)/?$") or short, subtitle = short, icon = "folder", detail = detail }
    end
  end
  for _, w in ipairs(list) do
    if type(w) == "table" and (w.focused == true or w.window_id == windows.focused_window_id) then
      add(w, "focused pane")
    end
  end
  for _, w in ipairs(list) do
    add(w, nil)
  end
  return items
end

-- answer_of reads a rex.ui answer: the id or text, the typed text of an
-- allow_other pick, or nil.
local function answer_of(v)
  if type(v) == "table" then
    return v.text
  end
  return v
end

-- start_agent is tuios_start_agent. It asks for each field the args leave
-- out: the harness, the machine (only when tuios has [hosts]), the folder
-- and the first prompt. It then runs start-agent with --no-wait, which
-- answers once the agent runs, well inside the 30 seconds Rex gives an
-- action, so a failure reaches the person as tuios's own message. The
-- prompt is typed once the agent is ready.
--
-- When no Rex app can show a question (no_client, unsupported), a run with
-- no field opens tuios's own New agent sheet, and a run with fields starts
-- the agent with the defaults for the rest, as a script expects. A field
-- given as an empty string is given: prompt= starts with no prompt.
local function start_agent(ctx, args)
  args = args or {}
  local s = session_or_error(ctx)
  local given = args.harness ~= nil or args.name ~= nil or args.prompt ~= nil or args.folder ~= nil or args.machine ~= nil
  local asking = true
  local stop
  -- ask puts one question, and returns the answer, or nil when there is
  -- none. It sets stop to "cancelled" or "sheet" when the run ends there.
  local function ask(kind, spec)
    if not asking or stop ~= nil then
      return nil
    end
    local v, why, detail
    if kind == "pick" then
      v, why, detail = rex.ui.pick(spec)
    else
      v, why, detail = rex.ui.input(spec)
    end
    if v ~= nil then
      return answer_of(v)
    end
    if why == "cancelled" then
      stop = "cancelled"
    elseif why == "no_client" or why == "unsupported" then
      asking = false
      if not given and loaded.sheet then
        stop = "sheet"
      end
    else
      unanswered(why, detail, start_how)
    end
    return nil
  end
  local harness = args.harness
  if harness == nil then
    local items = M.harness_items(loaded.harnesses, opts.harness)
    harness = ask("pick", {
      title = "Start an agent",
      placeholder = "Filter agents, or type a command",
      confirm = "Use this agent",
      items = items,
      allow_other = true,
    })
  end
  local machine = args.machine
  if machine == nil and asking and stop == nil then
    local ok, hosts = pcall(json_call, { "hosts", "--json" })
    local list = ok and type(hosts.hosts) == "table" and hosts.hosts or {}
    if #list > 0 then
      local items = { { id = "local", title = "This machine", icon = "terminal" } }
      for _, h in ipairs(list) do
        if type(h) == "table" and type(h.host) == "string" and h.host ~= "" and h.host ~= "local" then
          items[#items + 1] = { id = h.host, title = h.host, subtitle = h.addr, icon = "server", detail = h.status }
        end
      end
      machine = ask("pick", { title = "Start it on", placeholder = "Filter machines", items = items })
      if machine == "local" then
        machine = ""
      end
    end
  end
  local folder = args.folder
  if folder == nil and asking and stop == nil then
    if filled(machine) then
      folder = ask("input", { title = "Folder on " .. machine, placeholder = "Empty: the home folder" })
    else
      local ok, windows = pcall(json_call, { "list-windows", "-s", s, "--json" })
      folder = ask("pick", {
        title = "Start it in",
        placeholder = "Filter folders, or type a path",
        items = M.folder_items(ok and windows or nil),
        allow_other = true,
      })
      if filled(folder) then
        folder = expand_home(folder)
      end
    end
  end
  local prompt = args.prompt
  if prompt == nil then
    prompt = ask("input", { title = "First prompt", placeholder = "Empty: no prompt", confirm = "Start the agent" })
  end
  if stop == "cancelled" then
    return { session = s, cancelled = true }
  end
  if stop == "sheet" then
    run({ "run-command", "-s", s, "Action", "new_agent" })
    return { session = s, opened = "the New agent sheet" }
  end
  local target = s
  if filled(machine) then
    target = machine .. ":" .. s
  end
  if not filled(harness) then
    harness = opts.harness
  end
  local argv = { "start-agent", harness, "-s", target, "--focus", "--no-wait", "--print-id" }
  if filled(args.name) then
    argv[#argv + 1] = "--name"
    argv[#argv + 1] = args.name
  end
  if filled(prompt) then
    argv[#argv + 1] = "--prompt"
    argv[#argv + 1] = prompt
  end
  if filled(folder) then
    argv[#argv + 1] = "--cwd"
    argv[#argv + 1] = filled(machine) and folder or M.folder_arg(folder)
  end
  local r = run(argv)
  return { session = s, window = (r.stdout or ""):match("^%s*(%S+)") }
end

-- switch_session is tuios_switch_session: pick a tuios session, or type a
-- new name, then show it. When the focused Rex pane shows a tuios client,
-- that client switches to the session, as go-to does. Otherwise a new Rex
-- window attaches it. args.session skips the question.
local function switch_session(ctx, args)
  args = args or {}
  local client = M.client_of(ctx)
  local name, create = args.session, args.create == true
  if not filled(name) then
    local sessions = json_call({ "ls", "--json" })
    local items = {}
    for _, x in ipairs(sessions) do
      if type(x) == "table" and type(x.name) == "string" and x.name ~= "" then
        local n = tonumber(x.window_count) or 0
        local sub = n .. (n == 1 and " pane" or " panes")
        if x.attached == true then
          sub = sub .. ", attached"
        end
        items[#items + 1] = {
          id = x.name, title = x.name, subtitle = sub, icon = "terminal",
          detail = client ~= nil and client.session == x.name and "shown here" or nil,
        }
      end
    end
    local v, why, detail = rex.ui.pick{
      title = client ~= nil and "Switch to a session" or "Attach a session",
      placeholder = "Filter sessions, or type a new name",
      items = items,
      allow_other = true,
    }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the session as an arg: session.")
    end
    if type(v) == "table" then
      name, create = v.text, true
    else
      name = v
    end
    if not filled(name) then
      return { cancelled = true }
    end
  end
  if client ~= nil then
    local argv = { "switch-session", "--client", tostring(client.client_id), name }
    if create then
      argv[#argv + 1] = "--create"
    end
    run(argv)
    return { session = name, switched = true }
  end
  local cmd = { M.program(), "attach", name }
  if create then
    cmd[#cmd + 1] = "--create"
  end
  local w, err = rex.session.new_window{
    layout = rex.layout.block{ flavor = "com.superlogical.terminal.shell", options = { command = cmd } },
  }
  if w == nil then
    error("Rex could not open a window: " .. tostring(err), 0)
  end
  return { session = name, window_id = w.window_id }
end

-- pane_block is a Rex terminal block that shows one tuios pane with tuios
-- pane-view. The pane and its session keep running when the block closes.
local function pane_block(session, window)
  return rex.layout.block{
    flavor = "com.superlogical.terminal.shell",
    options = { command = { M.program(), "pane-view", "-s", session, "-w", window } },
  }
end

-- M.pane_items are the rex.ui.pick items for the panes of this machine that
-- tuios list-windows --all --json gives. Each id is the session, a tab, and
-- the window id.
function M.pane_items(listing)
  local items = {}
  for _, p in ipairs(type(listing) == "table" and type(listing.panes) == "table" and listing.panes or {}) do
    if type(p) == "table" and filled(p.session) and filled(p.window_id) and not filled(p.host) then
      local title = filled(p.name) and p.name or filled(p.title) and p.title or p.window_id:sub(1, 8)
      local sub = p.session
      if filled(p.agent_state) then
        sub = sub .. ", " .. p.agent_state
      end
      items[#items + 1] = { id = p.session .. "\t" .. p.window_id, title = one_line(title, 80), subtitle = sub, icon = "terminal" }
    end
  end
  return items
end

-- M.session_items are the rows "All panes of SESSION" that tuios_open_pane
-- adds after the panes, one for each session of items. Each id is a tab
-- and the session, so the id has no session part before the tab.
function M.session_items(items)
  local out, seen = {}, {}
  for _, it in ipairs(items) do
    local s = type(it.id) == "string" and it.id:match("^(.-)\t") or nil
    if filled(s) and not seen[s] then
      seen[s] = true
      out[#out + 1] = { id = "\t" .. s, title = "All panes of " .. s, subtitle = "A new Rex tab with one split for each pane", icon = "terminal" }
    end
  end
  return out
end

-- open_pane is tuios_open_pane: pick a tuios pane of this machine and show
-- it in a new Rex split beside the focused block. args.session and
-- args.window skip the question.
local function open_pane(ctx, args)
  args = args or {}
  local session, window = args.session, args.window
  if not (filled(session) and filled(window)) then
    local items = M.pane_items(json_call({ "list-windows", "--all", "--json" }))
    if #items == 0 then
      error("tuios has no pane on this machine. Start tuios, then run this again.", 0)
    end
    for _, it in ipairs(M.session_items(items)) do
      items[#items + 1] = it
    end
    local v, why, detail = rex.ui.pick{ title = "Show a tuios pane", placeholder = "Filter panes", items = items, confirm = "Show it here" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the pane as args: session and window.")
    end
    session, window = v:match("^(.-)\t(.*)$")
    if session == "" then
      return M.mirror(ctx, { session = window })
    end
  end
  local r, err = M.split_beside(ctx, {
    anchor_id = ctx.block_id, direction = "horizontal", side = "after", focus = true,
    layout = pane_block(session, window),
  })
  if r == nil then
    error("Rex could not open a split: " .. tostring(err), 0)
  end
  return { session = session, window = window, block_ids = r.block_ids }
end

-- M.mirror_max is the most panes tuios_mirror_session shows in one window.
M.mirror_max = 8

-- M.mirror_layout is a layout with one pane-view block for each window of
-- the session: halves side by side, then halves one above the other.
function M.mirror_layout(session, windows, side_by_side)
  if #windows == 1 then
    return pane_block(session, windows[1])
  end
  local a, b = {}, {}
  for i, w in ipairs(windows) do
    if i <= math.ceil(#windows / 2) then
      a[#a + 1] = w
    else
      b[#b + 1] = w
    end
  end
  local split = side_by_side and rex.layout.horizontal or rex.layout.vertical
  return split(#a / #windows, M.mirror_layout(session, a, not side_by_side), M.mirror_layout(session, b, not side_by_side))
end

-- mirror_session is tuios_mirror_session: a new Rex window with one split
-- for each pane of a tuios session, each shown with tuios pane-view. The
-- session is args.session, else the one the focused pane shows, else Rex
-- asks.
local function mirror_session(ctx, args)
  return M.mirror(ctx, args)
end

function M.mirror(ctx, args)
  args = args or {}
  local session = args.session
  if not filled(session) then
    local ok, s = pcall(M.session_of, ctx)
    session = ok and s or nil
  end
  if not filled(session) then
    local items = {}
    for _, x in ipairs(json_call({ "ls", "--json" })) do
      if type(x) == "table" and filled(x.name) then
        local n = tonumber(x.window_count) or 0
        items[#items + 1] = { id = x.name, title = x.name, subtitle = n .. (n == 1 and " pane" or " panes"), icon = "terminal" }
      end
    end
    if #items == 0 then
      error("tuios has no session on this machine. Start tuios, then run this again.", 0)
    end
    local v, why, detail = rex.ui.pick{ title = "Mirror a tuios session", placeholder = "Filter sessions", items = items }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the session as an arg: session.")
    end
    session = v
  end
  local windows = {}
  for _, w in ipairs(json_call({ "list-windows", "-s", session, "--json" }).windows or {}) do
    if type(w) == "table" and filled(w.window_id) and w.minimized ~= true and #windows < M.mirror_max then
      windows[#windows + 1] = w.window_id
    end
  end
  if #windows == 0 then
    error("The tuios session " .. session .. " has no pane to show.", 0)
  end
  local w, err = rex.session.new_window{ layout = M.mirror_layout(session, windows, true) }
  if w == nil then
    error("Rex could not open a window: " .. tostring(err), 0)
  end
  return { session = session, window_id = w.window_id, block_ids = w.block_ids }
end


-- M.backend_session is the tuios session that backend blocks put their panes
-- in, unless setup{ backend = { session = ... } } names another.
M.backend_session = "rex"

-- M.backend_keys are the keys backend mode takes from Rex: Rex's own keys
-- for a new split and a new tab (its Mac Actions page), so a split or tab
-- you open the usual way is a tuios pane.
M.backend_keys = {
  { "cmd+d", "tuios_split", { direction = "right" } },
  { "shift+cmd+d", "tuios_split", { direction = "down" } },
  { "shift+cmd+right", "tuios_split", { direction = "right" } },
  { "shift+cmd+left", "tuios_split", { direction = "left" } },
  { "shift+cmd+down", "tuios_split", { direction = "down" } },
  { "shift+cmd+up", "tuios_split", { direction = "up" } },
  { "cmd+enter", "tuios_split", { direction = "auto" } },
  { "cmd+t", "tuios_new_tab" },
}

local terminal = "com.superlogical.terminal"

-- backend_opts is setup's backend option as a table, or nil when backend
-- mode is off.
local function backend_opts()
  local b = opts and opts.backend
  if b == true then
    return {}
  end
  if type(b) == "table" then
    return b
  end
  return nil
end

local function backend_session()
  local b = backend_opts() or {}
  return filled(b.session) and b.session or M.backend_session
end

-- M.resume_commands are the commands pane-view reports for Rex to run again
-- after a restart, by trust rule name. The blocks that tuios.lua makes pass
-- --rex-bin, so the command starts with that same program and names it again.
-- A block that runs pane-view --new without --rex-bin, as Rex's startup
-- command does, reports "tuios" when PATH finds that same tuios, and the path
-- of the tuios binary otherwise: the "tuios" and "tuios_path" forms.
-- --server follows -w when the daemon has a name.
function M.resume_commands(prog)
  local function own(first, ...)
    local c = { first, "pane-view", "--own", "-s", rex.match.name, "-w", rex.match.name }
    for _, a in ipairs({ ... }) do
      c[#c + 1] = a
    end
    return c
  end
  return {
    tuios = own("tuios"),
    tuios_server = own("tuios", "--server", rex.match.name),
    tuios_path = own(prog),
    tuios_path_server = own(prog, "--server", rex.match.name),
    tuios_bin = own(prog, "--rex-bin", prog),
    tuios_bin_server = own(prog, "--server", rex.match.name, "--rex-bin", prog),
  }
end

-- M.owned_pane reads the resume record of a block that tuios pane-view
-- --new or --own runs in, and returns the pane's session and window id.
function M.owned_pane(records)
  for _, r in ipairs(type(records) == "table" and type(records.records) == "table" and records.records or {}) do
    local c = type(r) == "table" and r.command
    if type(c) == "table" and c[2] == "pane-view" and c[3] == "--own" and c[4] == "-s" and c[6] == "-w" then
      return c[5], c[7]
    end
  end
  return nil
end

local function block_pane(block_id)
  if not filled(block_id) then
    return nil
  end
  return M.owned_pane(rex.block.call(terminal, "program_resume_records", { block_id = block_id }))
end

-- block_cwd is the folder a new split beside the block starts in: the tuios
-- pane's folder for a block that shows one, else the folder Rex knows. Rex
-- gives the shell's own report first, a file:// URL, then the folder of the
-- program in the block, which is also the one to use when the report names
-- another machine.
local function block_cwd(block_id)
  if not filled(block_id) then
    return nil
  end
  local session, window = block_pane(block_id)
  if session ~= nil then
    local ok, listing = pcall(json_call, { "list-windows", "--all", "--json" })
    for _, p in ipairs(ok and type(listing.panes) == "table" and listing.panes or {}) do
      if type(p) == "table" and p.session == session and p.window_id == window and M.local_dir(p.cwd) then
        return M.local_dir(p.cwd)
      end
    end
  end
  local pwd = rex.block.call(terminal, "pwd", { block_id = block_id })
  if type(pwd) == "table" and M.local_dir(pwd.pwd) then
    return M.local_dir(pwd.pwd)
  end
  local proc = rex.block.call(terminal, "process", { block_id = block_id })
  local fg = type(proc) == "table" and (proc.foreground or proc.child)
  if type(fg) == "table" then
    return M.local_dir(fg.cwd)
  end
  return nil
end

-- M.folder_arg is the folder argument of an action as a path on this machine:
-- ~ is the home folder, and a file:// URL is read as block_cwd reads one.
function M.folder_arg(folder)
  if not filled(folder) then
    return nil
  end
  local dir = M.local_dir(expand_home(folder))
  if dir == nil then
    error("folder " .. folder .. " is not a folder on this machine.", 0)
  end
  return dir
end

-- M.backend_block is a Rex terminal block that opens a new tuios pane with
-- tuios pane-view --new. The pane belongs to the block. name, when given,
-- names the pane.
function M.backend_block(session, cwd, name)
  local cmd = { M.program(), "pane-view", "--new", "-s", session, "--rex-bin", M.program() }
  if filled(name) then
    cmd[#cmd + 1] = "--name"
    cmd[#cmd + 1] = name
  end
  local options = { command = cmd, shell = "none" }
  if filled(cwd) then
    cmd[#cmd + 1] = "--cwd"
    cmd[#cmd + 1] = cwd
    options.cwd = cwd
  end
  return rex.layout.block{ flavor = "com.superlogical.terminal.shell", options = options }
end

local split_sides = {
  right = { "horizontal", "after" },
  left = { "horizontal", "before" },
  down = { "vertical", "after" },
  up = { "vertical", "before" },
}

-- M.auto_direction splits a block side by side when it is wide, else one
-- above the other. A cell is about twice as tall as it is wide.
function M.auto_direction(size)
  local cols = type(size) == "table" and tonumber(size.columns) or 0
  local rows = type(size) == "table" and tonumber(size.rows) or 0
  if cols >= rows * 2 then
    return "right"
  end
  return "down"
end

-- split is tuios_split: a new Rex split beside the focused block, with a new
-- tuios pane in it.
local function split(ctx, args)
  args = args or {}
  local dir = filled(args.direction) and args.direction or "right"
  if dir == "auto" then
    dir = M.auto_direction(filled(ctx.block_id) and rex.block.call(terminal, "size", { block_id = ctx.block_id }) or nil)
  end
  local side = split_sides[dir]
  if side == nil then
    error("direction is right, left, down, up or auto, not " .. tostring(dir) .. ".", 0)
  end
  local session = filled(args.session) and args.session or backend_session()
  local r, err = M.split_beside(ctx, {
    anchor_id = filled(ctx.block_id) and ctx.block_id or nil,
    direction = side[1], side = side[2], focus = true,
    layout = M.backend_block(session, M.folder_arg(args.folder) or block_cwd(ctx.block_id)),
  })
  if r == nil then
    error("Rex could not open a split: " .. tostring(err), 0)
  end
  return { session = session, block_ids = r.block_ids }
end

-- new_tab is tuios_new_tab: a new Rex tab with a new tuios pane in it.
local function new_tab(ctx, args)
  args = args or {}
  local session = filled(args.session) and args.session or backend_session()
  local w, err = rex.session.new_window{
    layout = M.backend_block(session, M.folder_arg(args.folder) or block_cwd(ctx.block_id)),
  }
  if w == nil then
    error("Rex could not open a tab: " .. tostring(err), 0)
  end
  return { session = session, window_id = w.window_id, block_ids = w.block_ids }
end

-- detach_block is tuios_detach_block: close the focused block and keep its
-- tuios pane running. tuios pane-view --rex-detach tells the pane-view
-- --new or --own of the block, by its REX_BLOCK, to leave the pane when
-- the block closes. A pane-view of an older tuios gets SIGUSR1 instead,
-- found among the processes of the block.
local function detach_block(ctx, args)
  args = args or {}
  local block = filled(args.block) and args.block or ctx.block_id
  if not filled(block) then
    error("No block has the focus. Give the block as an argument: block.", 0)
  end
  local session, window = block_pane(block)
  if session ~= nil then
    if not pcall(run, { "pane-view", "--rex-detach", block }) then
      local pid = M.pane_view_pid(block)
      if pid == nil then
        error("tuios pane-view does not run in this block. Nothing was closed.", 0)
      end
      local r = rex.exec({ "kill", "-USR1", tostring(pid) }, { timeout = 5 })
      if r == nil or not r.ok then
        error("tuios pane-view did not get the signal. The block stays open.", 0)
      end
      rex.exec({ "sleep", "0.2" })
    end
  elseif M.viewed_session(block) == nil then
    error("This block does not show a tuios pane. Nothing was closed.", 0)
  end
  local ok, err = rex.call("block.close", { session_id = ctx.session_id, block_id = block })
  if ok == nil then
    error("Rex could not close the block: " .. tostring(err), 0)
  end
  return { session = session, window = window, block_id = block }
end

-- M.buffer_items turns tuios list-buffers --json into rex.ui.pick items,
-- newest first, as tuios lists them. Each id is the buffer name.
function M.buffer_items(list)
  local items = {}
  for _, b in ipairs(type(list) == "table" and type(list.buffers) == "table" and list.buffers or {}) do
    if type(b) == "table" and filled(b.name) then
      local sub = tostring(tonumber(b.bytes) or 0) .. " bytes"
      if filled(b.pane) then
        sub = sub .. ", from " .. b.pane
      end
      items[#items + 1] = { id = b.name, title = one_line(filled(b.sample) and b.sample or b.name, 80), subtitle = b.name .. ", " .. sub, icon = "document" }
    end
  end
  return items
end

-- paste_into pastes a tuios paste buffer (nil for the newest) into the
-- focused block. A block that shows a tuios pane gets it through tuios
-- paste-buffer, which follows the pane's bracketed paste mode. A block with a
-- tuios client gets it in the focused pane of the client's session. Any other
-- Rex block gets the text as a Rex paste event.
local function paste_into(ctx, name)
  local block = filled(ctx.block_id) and ctx.block_id or nil
  local function named(argv)
    if name ~= nil then
      argv[#argv + 1] = "-b"
      argv[#argv + 1] = name
    end
    return argv
  end
  if block ~= nil and M.pane_view_pid(block) ~= nil then
    local session, window = M.viewed_pane(block)
    if session ~= nil and window ~= nil then
      json_call(named({ "paste-buffer", "--json", "-s", session, "-w", window }))
      return { session = session, window = window, buffer = name }
    end
  end
  local c = block ~= nil and M.client_of(ctx) or nil
  if c ~= nil then
    json_call(named({ "paste-buffer", "--json", "-s", c.session }))
    return { session = c.session, buffer = name }
  end
  if block == nil then
    error("No block has the focus. Focus a terminal, then run this again.", 0)
  end
  local b = json_call(named({ "show-buffer", "--json" }))
  local ok, err = rex.call("block.event", {
    session_id = ctx.session_id, block_id = block,
    event = { type = "paste", payload = { text = tostring(b.data or "") } },
  })
  if ok == nil then
    error("Rex could not paste into the block: " .. tostring(err), 0)
  end
  return { block_id = block, buffer = b.name }
end

-- paste_buffer is tuios_paste_buffer: pick a tuios paste buffer and paste it
-- into the focused block.
local function paste_buffer(ctx, args)
  args = args or {}
  local name = filled(args.buffer) and args.buffer or nil
  if name == nil then
    local items = M.buffer_items(json_call({ "list-buffers", "--json" }))
    if #items == 0 then
      error("tuios has no paste buffer. Copy some text in tuios, or run tuios set-buffer, then run this again.", 0)
    end
    local v, why, detail = rex.ui.pick{ title = "Paste a tuios buffer", placeholder = "Filter buffers", items = items, confirm = "Paste" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the buffer as an argument: buffer.")
    end
    name = v
  end
  return paste_into(ctx, name)
end

-- M.ghostty_colours reads a Ghostty theme file, as tuios theme export
-- --format ghostty writes it, into the args of Rex's terminal set_theme: the
-- foreground, the background, the cursor, the 16 palette colours as
-- "index=#rrggbb", and the scheme from tuios's first line.
function M.ghostty_colours(text)
  local out = { palette = {} }
  for line in tostring(text or ""):gmatch("[^\n]+") do
    local k, v = line:match("^%s*([%w%-]+)%s*=%s*(.-)%s*$")
    if k == "palette" then
      local i, c = v:match("^(%d+)%s*=%s*(#%x%x%x%x%x%x)$")
      if i ~= nil then
        out.palette[#out.palette + 1] = i .. "=" .. c
      end
    elseif k == "background" then
      out.background = v
    elseif k == "foreground" then
      out.foreground = v
    elseif k == "cursor-color" then
      out.cursor = v
    end
  end
  local scheme = tostring(text or ""):match("^# tuios theme .-, (%a+)\n")
  if scheme == "light" or scheme == "dark" then
    out.scheme = scheme
  end
  return out
end

-- tuios_blocks lists the Rex blocks, in every Rex session, that show a tuios
-- pane of this machine, each as { session_id, block_id }. A block is one
-- that tuios list-windows names, or one with the resume record of an owned
-- pane-view.
local function tuios_blocks()
  -- An action reaches only its own Rex session until it attaches to all.
  pcall(rex.call, "session.attach_all", { event_scope = "session" })
  local ok, listing = pcall(json_call, { "list-windows", "--all", "--json" })
  local named = {}
  for _, p in ipairs(ok and type(listing.panes) == "table" and listing.panes or {}) do
    for _, b in ipairs(type(p) == "table" and not filled(p.host) and type(p.rex_blocks) == "table" and p.rex_blocks or {}) do
      named[b] = true
    end
  end
  local out = {}
  local list = rex.call("session.list")
  for _, s in ipairs(type(list) == "table" and type(list.sessions) == "table" and list.sessions or {}) do
    local blocks = rex.call("session.list_blocks", { session_id = s.session_id })
    for _, b in ipairs(type(blocks) == "table" and type(blocks.blocks) == "table" and blocks.blocks or {}) do
      if type(b) == "table" and b.creator_name == TERMINAL and b.placement == "placed"
        and (named[b.block_id] or block_pane(b.block_id) ~= nil) then
        out[#out + 1] = { session_id = s.session_id, block_id = b.block_id }
      end
    end
  end
  return out
end

-- use_theme is tuios_theme: give Rex the colours of a tuios theme. It writes
-- the theme as a Ghostty theme file next to tuios's config.toml, asks the
-- Rex app to import it, and sets the colours of each block that shows a
-- tuios pane.
local function use_theme(ctx, args)
  args = args or {}
  local argv = { "theme", "export" }
  if filled(args.theme) then
    argv[#argv + 1] = args.theme
  end
  argv[#argv + 1] = "--format"
  argv[#argv + 1] = "ghostty"
  local text = run(argv).stdout or ""
  local id = text:match("^# tuios theme .- %(([^)]+)%)") or args.theme
  if not filled(id) or not id:match("^[%w_.%-]+$") then
    error("tuios gave a theme with no usable name: " .. tostring(id), 0)
  end
  local cfg = (run({ "config", "path" }).stdout or ""):gsub("%s+$", "")
  local dir = cfg:match("^(.*)/[^/]+$")
  if not filled(dir) then
    error("tuios config path gave no folder: " .. cfg, 0)
  end
  dir = dir .. "/rex-themes"
  local made = rex.exec({ "mkdir", "-p", dir }, { timeout = 5 })
  if made == nil or not made.ok then
    error("tuios could not make the folder " .. dir .. ".", 0)
  end
  local path = dir .. "/tuios-" .. id
  local f, ferr = io.open(path, "w")
  if f == nil then
    error("tuios could not write " .. path .. ": " .. tostring(ferr), 0)
  end
  f:write(text)
  f:close()
  local colours = M.ghostty_colours(text)
  local set, failed = 0, {}
  for _, blk in ipairs(tuios_blocks()) do
    local b = blk.block_id
    local ok, r, err = pcall(rex.call, TERMINAL .. ".set_theme", {
      session_id = blk.session_id, block_id = b,
      args = {
        foreground = colours.foreground, background = colours.background,
        cursor = colours.cursor, palette = colours.palette, scheme = colours.scheme,
      },
    })
    if not ok then
      ok, err = false, r
    elseif r == nil then
      ok = false
    end
    if ok then
      set = set + 1
    else
      failed[#failed + 1] = b .. " (" .. tostring(err) .. ")"
    end
  end
  local out = { theme = id, file = path, blocks = set }
  if #failed > 0 then
    out.blocks_note = "Rex did not set the colours of " .. table.concat(failed, ", ")
  end
  local why
  if not app_asked(ctx) then
    why = "no Rex app asked for the action"
  else
    local ok, err = pcall(rex.client.queue, "client.theme.import", { path = path })
    why = not ok and tostring(err) or nil
  end
  out.imported = why == nil
  if why ~= nil then
    out.import_note = "Rex did not import the theme, since " .. why .. ". Import " .. path
      .. " in Rex's Settings > Themes > Import Theme, or run this from a Rex app."
  end
  return out
end

-- The tuios key actions that Rex runs with an action of this file in a block
-- that shows a tuios pane (see M.native).
local function split_in_session(direction)
  return function(ctx)
    return split(ctx, { direction = direction, session = M.viewed_session(ctx.block_id) })
  end
end
M.native.split_vertical = split_in_session("right")
M.native.split_horizontal = split_in_session("down")
M.native.new_window = split_in_session("auto")
M.native.prefix_detach = function(ctx)
  return detach_block(ctx, {})
end
M.native.paste_buffer = function(ctx)
  return paste_into(ctx, nil)
end
M.native.choose_buffer = function(ctx)
  return paste_buffer(ctx, {})
end

-- shifted maps a character typed with shift on a US keyboard to the key
-- under it, since Rex names a key by the key, with its modifiers.
local shifted = {
  ["!"] = "1", ["@"] = "2", ["#"] = "3", ["$"] = "4", ["%"] = "5", ["^"] = "6", ["&"] = "7",
  ["*"] = "8", ["("] = "9", [")"] = "0", ["_"] = "-", ["+"] = "=", ["{"] = "[", ["}"] = "]",
  ["|"] = "\\", [":"] = ";", ['"'] = "'", ["<"] = ",", [">"] = ".", ["?"] = "/", ["~"] = "`",
}

-- M.rex_key is one tuios key press as Rex writes it: an upper-case letter or a
-- shifted character is shift and the key under it, so "P" is shift+p and "#"
-- is shift+3. Rex joins the keys of a sequence with >, so > itself is
-- shift+. too.
function M.rex_key(key)
  if #key == 1 then
    if key:match("^%u$") then
      return "shift+" .. key:lower()
    end
    if shifted[key] ~= nil then
      return "shift+" .. shifted[key]
    end
  end
  return key
end

-- The prefix key actions the tuios mode leaves out: Escape already leaves a
-- Rex mode and cancels a sequence.
local prefix_skip = { prefix_cancel = true, prefix_exit_mode = true }

-- M.prefix_keys turns tuios keybinds list --json into the keys of the tuios
-- key mode, each { key, action }: every key of tuios's prefix map with the
-- prefix key left out, so "ctrl+b c" is "c". A key of a sub-map, such as
-- "ctrl+b t x", is the Rex sequence "t>x", and the key that opens the sub-map
-- in tuios ("t") is left out, since in Rex it starts the sequence. A key
-- that two tuios names give, such as "}" and "shift+]", binds once.
function M.prefix_keys(rows)
  local leader
  for _, r in ipairs(type(rows) == "table" and rows or {}) do
    if type(r) == "table" and r.scope == "prefix" and filled(r.chord) then
      leader = r.chord
      break
    end
  end
  if leader == nil then
    return {}
  end
  local function rest(k)
    if type(k) == "string" and k:sub(1, #leader + 1) == leader .. " " then
      return k:sub(#leader + 2)
    end
    return nil
  end
  local opens = {}
  for _, r in ipairs(rows) do
    if type(r) == "table" and type(r.scope) == "string" and r.scope:sub(1, 7) == "prefix." then
      local k = rest(r.chord)
      if k ~= nil then
        opens[k] = true
      end
    end
  end
  local out, seen = {}, {}
  for _, r in ipairs(rows) do
    local scope = type(r) == "table" and type(r.scope) == "string" and r.scope or ""
    local sub = scope:sub(1, 7) == "prefix." and rest(r.chord) ~= nil
    if (scope == "prefix" or sub) and filled(r.action) and not prefix_skip[r.action] then
      for _, k in ipairs(type(r.keys) == "table" and r.keys or {}) do
        local tail = rest(k)
        if tail ~= nil and not (scope == "prefix" and opens[tail]) then
          local parts = {}
          for p in tail:gmatch("%S+") do
            parts[#parts + 1] = M.rex_key(p)
          end
          local key = table.concat(parts, ">")
          if not seen[key] then
            seen[key] = true
            out[#out + 1] = { key = key, action = r.action }
          end
        end
      end
    end
  end
  return out
end

-- M.keybinds asks tuios for its keys. It returns the decoded answer of tuios
-- keybinds list --json, or nil and why not. It never raises, as M.list.
function M.keybinds()
  local ok, prog = pcall(M.program)
  if not ok then
    return nil, tostring(prog)
  end
  local rok, r = pcall(rex.exec, { prog, "keybinds", "list", "--json" }, { timeout = 5 })
  if not rok or r == nil or not r.ok then
    return nil, prog .. " keybinds list --json failed, so the tuios mode has no prefix keys"
  end
  local dok, rows = pcall(rex.json.decode, r.stdout or "")
  if not dok or type(rows) ~= "table" then
    return nil, prog .. " keybinds list --json gave no list of keys"
  end
  return rows
end

-- tuios_key runs one tuios key action for the focused block (see key_action).
-- The keys of the tuios mode run it.
local function run_key(ctx, args)
  args = args or {}
  if not filled(args.action) then
    error("Give the tuios action as an argument: action.", 0)
  end
  return key_action(ctx, args.action)
end

-- M.rex_blocks lists the Rex blocks that show a tuios pane, by the pane's
-- window id. listing is tuios list-windows --all --json: each pane-view
-- tells tuios its REX_BLOCK, and the listing gives them as rex_blocks. A
-- block that the listing does not name, as with an older tuios daemon, is
-- found by its resume record, which only an owned pane-view writes.
function M.rex_blocks(listing)
  local placed, order = {}, {}
  local list = rex.call("session.list")
  for _, s in ipairs(type(list) == "table" and type(list.sessions) == "table" and list.sessions or {}) do
    local blocks = rex.call("session.list_blocks", { session_id = s.session_id })
    for _, b in ipairs(type(blocks) == "table" and type(blocks.blocks) == "table" and blocks.blocks or {}) do
      if type(b) == "table" and b.creator_name == terminal and b.placement == "placed" and b.label ~= M.rail_label then
        placed[b.block_id] = s.session_id
        order[#order + 1] = b.block_id
      end
    end
  end
  local out, used = {}, {}
  for _, p in ipairs(type(listing) == "table" and type(listing.panes) == "table" and listing.panes or {}) do
    if type(p) == "table" and filled(p.window_id) and type(p.rex_blocks) == "table" then
      for _, b in ipairs(p.rex_blocks) do
        if placed[b] ~= nil and out[p.window_id] == nil then
          out[p.window_id] = { session_id = placed[b], block_id = b }
          used[b] = true
        end
      end
    end
  end
  for _, b in ipairs(order) do
    if not used[b] then
      local _, window = block_pane(b)
      if window ~= nil and out[window] == nil then
        out[window] = { session_id = placed[b], block_id = b }
      end
    end
  end
  return out
end

local state_icons = { needs_input = "person", blocked = "person", working = "clock", idle = "terminal" }

-- M.rail_items are the rex.ui.pick rows of tuios_rail: one per pane of this
-- machine, agents that wait first, then agents, then the other panes. waits
-- maps a window id to the unix nanoseconds since it waits. shown maps a
-- window id to the Rex block that shows it.
function M.rail_items(listing, waits, shown)
  local rows = {}
  for _, p in ipairs(type(listing) == "table" and type(listing.panes) == "table" and listing.panes or {}) do
    if type(p) == "table" and filled(p.session) and filled(p.window_id) and not filled(p.host) then
      local state = filled(p.agent_state) and p.agent_state ~= "none" and p.agent_state or nil
      local since = waits and waits[p.window_id]
      local rank = since and 0 or state and 1 or 2
      local title = filled(p.name) and p.name or filled(p.title) and p.title or p.window_id:sub(1, 8)
      local sub = p.session
      if state then
        sub = sub .. ", " .. state:gsub("_", " ")
      end
      if shown and shown[p.window_id] then
        sub = sub .. ", shown in Rex"
      end
      rows[#rows + 1] = {
        rank = rank, since = since or 0,
        item = {
          id = p.session .. "\t" .. p.window_id, title = one_line(title, 80), subtitle = sub,
          icon = since and "person" or state_icons[state or ""] or "terminal",
          detail = since and M.waited(since) or nil,
        },
      }
    end
  end
  table.sort(rows, function(a, b)
    if a.rank ~= b.rank then
      return a.rank < b.rank
    end
    if a.since ~= b.since then
      return a.since < b.since
    end
    return a.item.id < b.item.id
  end)
  local items = {}
  for _, r in ipairs(rows) do
    items[#items + 1] = r.item
  end
  return items
end

-- rail is tuios_rail: pick an agent or a pane of this machine. Rex focuses
-- the block that shows it, or shows it in a new split.
local function rail(ctx, args)
  args = args or {}
  if filled(args.show) then
    return M.rail_show(ctx, args)
  end
  local session, window = args.session, args.window
  local listing = json_call({ "list-windows", "--all", "--json" })
  if not (filled(session) and filled(window)) then
    local waits = {}
    local ok, waiting = pcall(M.waiting)
    for _, it in ipairs(ok and waiting or {}) do
      if not filled(it.host) then
        waits[it.window] = tonumber(it.since) or 0
      end
    end
    local items = M.rail_items(listing, waits, M.rex_blocks(listing))
    if #items == 0 then
      error("tuios has no pane on this machine. Start tuios, then run this again.", 0)
    end
    local v, why, detail = rex.ui.pick{ title = "tuios", placeholder = "Filter agents and panes", items = items, confirm = "Go to it" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the pane as args: session and window.")
    end
    session, window = v:match("^(.-)\t(.*)$")
  end
  local at = M.shown_blocks(listing)[session .. "\t" .. window]
  if at ~= nil then
    local r, err = rex.session.focus_block{ session_id = at.session_id, block_id = at.block_id }
    if r == nil then
      error("Rex could not focus the block: " .. tostring(err), 0)
    end
    return { session = session, window = window, block_id = at.block_id, focused = true }
  end
  local r = M.open_beside(ctx, pane_block(session, window))
  return { session = session, window = window, block_ids = r.block_ids }
end

M.rail_label = "tuios rail"

-- tiled_layout is the layout of the tiled layer of the window that holds
-- block_id, or of the active window when block_id is nil.
local function tiled_layout(session_id, block_id)
  local view = rex.call("session.view", { session_id = session_id })
  if type(view) ~= "table" or type(view.windows) ~= "table" then
    return nil
  end
  local function holds(node)
    if type(node) ~= "table" then
      return false
    end
    if node.block_id == block_id then
      return true
    end
    return type(node.split) == "table" and (holds(node.split.before) or holds(node.split.after))
  end
  for _, w in ipairs(view.windows) do
    for _, layer in ipairs(type(w.layers) == "table" and w.layers or {}) do
      if layer.kind == "tiled" and type(layer.layout) == "table" then
        if (block_id ~= nil and holds(layer.layout)) or (block_id == nil and w.window_id == view.active_window_id) then
          return layer.layout
        end
      end
    end
  end
  return nil
end

local function node_id(node)
  if type(node.split) == "table" then
    return node.split.split_id
  end
  return node.block_id
end

-- M.beside_rail is the split or block beside the tuios rail-view block
-- block_id, so a pane the rail-view opens goes beside the other blocks and
-- leaves the rail narrow. It is nil when block_id is no rail-view block.
function M.beside_rail(session_id, block_id)
  local root = tiled_layout(session_id, block_id)
  if type(root) ~= "table" or type(root.split) ~= "table" then
    return nil
  end
  local s = root.split
  if s.direction == "horizontal" and type(s.before) == "table" and s.before.block_id == block_id and type(s.after) == "table" then
    return node_id(s.after)
  end
  return nil
end

local function first_block(node)
  while type(node) == "table" and type(node.split) == "table" do
    node = node.split.before
  end
  return type(node) == "table" and node.block_id or nil
end

-- M.rail_of finds the tuios rail-view block in view, a session.view result:
-- the block on the left of the top split of the window that holds block_id,
-- or of the active window. It gives the rail block, the first block on the
-- right of the border, and the part of the width the rail has.
function M.rail_of(view, block_id)
  for _, w in ipairs(type(view) == "table" and type(view.windows) == "table" and view.windows or {}) do
    local labels, layers = {}, type(w.layers) == "table" and w.layers or {}
    for _, layer in ipairs(layers) do
      for _, b in ipairs(type(layer) == "table" and type(layer.blocks) == "table" and layer.blocks or {}) do
        if type(b) == "table" and b.block_id ~= nil then
          labels[b.block_id] = b.label or ""
        end
      end
    end
    local mine = block_id == nil and w.window_id == view.active_window_id or block_id ~= nil and labels[block_id] ~= nil
    for _, layer in ipairs(mine and layers or {}) do
      local s = type(layer) == "table" and layer.kind == "tiled" and type(layer.layout) == "table" and layer.layout.split
      if type(s) == "table" and s.direction == "horizontal" and type(s.before) == "table" and labels[s.before.block_id] == M.rail_label then
        return { rail = s.before.block_id, beside = first_block(s.after), ratio = tonumber(s.ratio) }
      end
    end
  end
  return nil
end

-- M.rail_watch is how long, in seconds, hold_rail watches the layout after a
-- split, and M.rail_poll how often it looks.
M.rail_watch = 1
M.rail_poll = 0.1

-- pause waits seconds. An action from the config file has no rex.sleep.
local function pause(seconds)
  if type(rex.sleep) == "function" then
    rex.sleep(seconds)
  else
    pcall(rex.exec, { "sleep", tostring(seconds) }, { timeout = 5 })
  end
end

-- M.hold_rail keeps the rail of the window that holds block_id at ratio of
-- the window width. With Autobalance splits on (Settings, Interface, Splits &
-- Focus), Rex for Mac evens out the panes of a tab when one opens. It does
-- that after the split is made, and it takes the rail to an even share. An
-- action from the config file gets no events, so hold_rail looks at the
-- layout for a short while and puts the border back each time it moved.
function M.hold_rail(session_id, block_id, ratio)
  if not filled(session_id) then
    return
  end
  local polls = math.ceil(M.rail_watch / M.rail_poll)
  for i = 0, polls do
    local rail = M.rail_of(rex.call("session.view", { session_id = session_id }), block_id)
    if rail == nil or rail.beside == nil or rail.ratio == nil then
      return
    end
    if math.abs(rail.ratio - ratio) > 0.001 then
      rex.session.resize_pane{ session_id = session_id, direction = "horizontal", before_block_id = rail.rail, after_block_id = rail.beside, ratio = ratio }
    end
    if i < polls then
      pause(M.rail_poll)
    end
  end
end

-- session_of is the Rex session of the action. An action run with a block
-- and no session (rex do -b) has no ctx.session_id, but its rex.session
-- calls default to the session of the block.
local function session_of(ctx)
  if filled(ctx.session_id) then
    return ctx.session_id
  end
  local ok, view = pcall(rex.session.view, {})
  return ok and type(view) == "table" and view.session_id or nil
end

-- M.split_beside is rex.session.new_split for a split in the window of the
-- focused block. The rail of that window keeps the width it had.
function M.split_beside(ctx, spec)
  local sid = session_of(ctx)
  local ok, view = pcall(rex.call, "session.view", { session_id = sid })
  local rail = filled(sid) and ok and M.rail_of(view, filled(ctx.block_id) and ctx.block_id or nil)
  local r, err = rex.session.new_split(spec)
  if r ~= nil and rail and type(r.block_ids) == "table" and r.block_ids[1] ~= nil then
    M.hold_rail(sid, r.block_ids[1], rail.ratio)
  end
  return r, err
end

-- rail_view is tuios_rail_view: show tuios rail-view in a narrow split on the
-- left of the window, or focus the rail-view block that is there.
local function rail_view(ctx, args)
  args = args or {}
  if tonumber(args.columns) ~= nil and tonumber(args.have) ~= nil then
    return M.fit_rail(ctx, tonumber(args.columns), tonumber(args.have))
  end
  local blocks = rex.call("session.list_blocks", { session_id = ctx.session_id })
  for _, b in ipairs(type(blocks) == "table" and type(blocks.blocks) == "table" and blocks.blocks or {}) do
    if type(b) == "table" and b.label == M.rail_label and b.placement == "placed" then
      local r, err = rex.session.focus_block{ session_id = ctx.session_id, block_id = b.block_id }
      if r == nil then
        error("Rex could not focus the block: " .. tostring(err), 0)
      end
      return { block_id = b.block_id, focused = true }
    end
  end
  local root = tiled_layout(ctx.session_id, filled(ctx.block_id) and ctx.block_id or nil)
  local ratio = tonumber(args.ratio) or 0.2
  local command = { M.program(), "rail-view" }
  if args.ratio == nil then
    command[#command + 1] = "--fit"
  end
  if ratio <= 0 or ratio >= 1 then
    error("ratio must be more than 0 and less than 1.", 0)
  end
  local r, err = rex.session.new_split{
    anchor_id = root and node_id(root) or nil, direction = "horizontal", side = "before", ratio = ratio, focus = false,
    layout = rex.layout.block{
      flavor = "com.superlogical.terminal.shell", label = M.rail_label,
      options = { command = command },
    },
  }
  if r == nil then
    error("Rex could not open a split: " .. tostring(err), 0)
  end
  M.hold_rail(session_of(ctx), r.block_ids[1], ratio)
  return { block_ids = r.block_ids }
end

-- owned_block is a Rex terminal block that shows the pane window of session
-- with pane-view --own, so the pane belongs to the block.
local function owned_block(session, window)
  return rex.layout.block{
    flavor = "com.superlogical.terminal.shell",
    options = { command = { M.program(), "pane-view", "--own", "-s", session, "-w", window, "--rex-bin", M.program() }, shell = "none" },
  }
end

-- M.pane_view_args reads the session and the window of a tuios pane-view
-- command line, or nil when it names no pane.
function M.pane_view_args(command)
  local words = {}
  for w in tostring(command):gmatch("%S+") do
    words[#words + 1] = w
  end
  local seen, session, window = false, nil, nil
  for i, w in ipairs(words) do
    if w == "pane-view" then
      seen = true
    elseif seen and (w == "-s" or w == "--session") then
      session = words[i + 1]
    elseif seen and (w == "-w" or w == "--window") then
      window = words[i + 1]
    elseif seen then
      session = w:match("^%-%-session=(.+)$") or session
      window = w:match("^%-%-window=(.+)$") or window
    end
  end
  if seen and filled(session) and filled(window) then
    return session, window
  end
  return nil
end

-- placed_blocks lists the placed Rex terminal blocks of every Rex session,
-- the rail-view block left out, each as { session_id, block_id }.
local function placed_blocks()
  local out = {}
  local list = rex.call("session.list")
  for _, s in ipairs(type(list) == "table" and type(list.sessions) == "table" and list.sessions or {}) do
    local blocks = rex.call("session.list_blocks", { session_id = s.session_id })
    for _, b in ipairs(type(blocks) == "table" and type(blocks.blocks) == "table" and blocks.blocks or {}) do
      if type(b) == "table" and b.creator_name == terminal and b.placement == "placed" and b.label ~= M.rail_label then
        out[#out + 1] = { session_id = s.session_id, block_id = b.block_id }
      end
    end
  end
  return out
end

-- M.shown_blocks maps "SESSION<tab>WINDOW" to the Rex block that shows the
-- pane: from the blocks tuios knows (listing is tuios list-windows --all
-- --json), then from the pane-view in each block. A pane on another
-- machine has the session HOST:SESSION, as pane-view takes it.
function M.shown_blocks(listing)
  local out, by_window = {}, M.rex_blocks(listing)
  for _, p in ipairs(type(listing) == "table" and type(listing.panes) == "table" and listing.panes or {}) do
    if type(p) == "table" and filled(p.session) and filled(p.window_id) and by_window[p.window_id] ~= nil then
      local s = filled(p.host) and (p.host .. ":" .. p.session) or p.session
      out[s .. "\t" .. p.window_id] = by_window[p.window_id]
    end
  end
  local ps
  for _, b in ipairs(placed_blocks()) do
    ps = ps or M.ps_table()
    for _, p in ipairs(block_processes(b.block_id, ps)) do
      local s, w = M.pane_view_args(p.command)
      if s ~= nil and out[s .. "\t" .. w] == nil then
        out[s .. "\t" .. w] = b
        break
      end
    end
  end
  return out
end

-- M.open_beside opens layout in a new split beside the blocks of the
-- window, so a split that the rail-view opens leaves the rail narrow.
function M.open_beside(ctx, layout)
  local anchor = filled(ctx.block_id) and ctx.block_id or nil
  local main = anchor and M.beside_rail(session_of(ctx), anchor)
  local r, err = M.split_beside(ctx, {
    anchor_id = main or anchor, direction = "horizontal", side = "after", focus = true, layout = layout,
  })
  if r == nil then
    error("Rex could not open a split: " .. tostring(err), 0)
  end
  return r
end

-- show_session shows the panes of a tuios session: Rex focuses a block
-- that shows one, or opens each pane that no block shows in one new tab,
-- laid out as tuios lays them out. A pane of the backend session belongs to
-- its block, as tuios_sync makes it.
local function show_session(ctx, session)
  local ok, list = pcall(json_call, { "list-windows", "-s", session, "--json" })
  if not ok then
    error("tuios could not list the panes of " .. session .. ": " .. tostring(list), 0)
  end
  local shown = M.shown_blocks(json_call({ "list-windows", "--all", "--json" }))
  local first, panes = nil, {}
  for _, w in ipairs(type(list.windows) == "table" and list.windows or {}) do
    if type(w) == "table" and filled(w.window_id) and w.scratch ~= true and w.rail == nil then
      local at = shown[session .. "\t" .. w.window_id]
      if at ~= nil then
        first = first or at
      elseif w.minimized ~= true and w.exited ~= true then
        panes[#panes + 1] = { id = w.window_id, x = tonumber(w.x) or 0, y = tonumber(w.y) or 0, width = tonumber(w.width) or 1, height = tonumber(w.height) or 1, workspace = tonumber(w.workspace) or 1 }
      end
    end
  end
  if #panes == 0 then
    if first == nil then
      error("The tuios session " .. session .. " has no pane to show.", 0)
    end
    local r, err = rex.session.focus_block{ session_id = first.session_id, block_id = first.block_id }
    if r == nil then
      error("Rex could not focus the block: " .. tostring(err), 0)
    end
    return { session = session, block_id = first.block_id, focused = true }
  end
  local ws = panes[1].workspace
  for _, p in ipairs(panes) do
    ws = math.min(ws, p.workspace)
  end
  local mine = {}
  for _, p in ipairs(panes) do
    if p.workspace == ws then
      mine[#mine + 1] = p
    end
  end
  local own = backend_opts() ~= nil and session == backend_session()
  local w, err = rex.session.new_window{
    layout = M.rect_layout(mine, function(id)
      if own then
        return owned_block(session, id)
      end
      return pane_block(session, id)
    end),
  }
  if w == nil then
    error("Rex could not open a tab: " .. tostring(err), 0)
  end
  return { session = session, opened = #mine, window_id = w.window_id, block_ids = w.block_ids }
end

-- client_block finds a Rex block that runs a tuios client of session.
local function client_block(session)
  local ok, r = pcall(run, { "list-clients", "--json" })
  local dok, clients = pcall(rex.json.decode, ok and r.stdout or "")
  local pids = {}
  for _, c in ipairs(dok and type(clients) == "table" and clients or {}) do
    if type(c) == "table" and c.session == session and tonumber(c.pid) ~= nil then
      pids[tonumber(c.pid)] = true
    end
  end
  if next(pids) == nil then
    return nil
  end
  local ps = M.ps_table()
  for _, b in ipairs(placed_blocks()) do
    for _, p in ipairs(block_processes(b.block_id, ps)) do
      if pids[p.pid] then
        return b
      end
    end
  end
  return nil
end

-- show_mail shows the mail of the agents of session in a tuios client:
-- the one a Rex block shows, else a new one in a new split.
local function show_mail(ctx, session)
  local at = client_block(session)
  if at ~= nil then
    rex.session.focus_block{ session_id = at.session_id, block_id = at.block_id }
  else
    M.open_beside(ctx, rex.layout.block{
      flavor = "com.superlogical.terminal.shell",
      options = { command = { M.program(), "attach", "-s", session }, shell = "none" },
    })
    for _ = 1, 50 do
      if shown_by_client(session) then
        break
      end
      pause(0.1)
    end
  end
  run({ "run-command", "-s", session, "Action", "prefix_mail" })
  return { session = session, mail = true }
end

-- M.rail_show is tuios_rail with show: what tuios rail-view asks Rex to show
-- for a row that is not one pane. show=session shows the panes of session,
-- show=new a new pane of session, show=file the file in the editor, as a new
-- pane of session, and show=mail the mail of session.
function M.rail_show(ctx, args)
  local session = filled(args.session) and args.session or backend_session()
  if args.show == "session" then
    return show_session(ctx, session)
  elseif args.show == "new" then
    local r = M.open_beside(ctx, M.backend_block(session, M.folder_arg(args.folder)))
    return { session = session, block_ids = r.block_ids }
  elseif args.show == "file" then
    if not filled(args.file) then
      error("show=file needs file.", 0)
    end
    local ok, editor = pcall(rex.json.decode, args.editor or "")
    if not ok or type(editor) ~= "table" or #editor == 0 then
      editor = { "vi" }
    end
    local cmd = { M.program(), "pane-view", "--new", "-s", session, "--rex-bin", M.program() }
    local options = { command = cmd, shell = "none" }
    local folder = M.folder_arg(args.folder)
    if filled(folder) then
      cmd[#cmd + 1] = "--cwd"
      cmd[#cmd + 1] = folder
      options.cwd = folder
    end
    cmd[#cmd + 1] = "--"
    for _, a in ipairs(editor) do
      cmd[#cmd + 1] = tostring(a)
    end
    cmd[#cmd + 1] = args.file
    local r = M.open_beside(ctx, rex.layout.block{ flavor = "com.superlogical.terminal.shell", options = options })
    return { session = session, file = args.file, block_ids = r.block_ids }
  elseif args.show == "mail" then
    return show_mail(ctx, session)
  end
  error("show is session, new, file or mail, not " .. tostring(args.show) .. ".", 0)
end

-- M.fit_rail sets the rail of the window that holds the block of ctx to
-- columns wide, from the width it has: have columns.
function M.fit_rail(ctx, columns, have)
  local sid = session_of(ctx)
  local rail = M.rail_of(rex.call("session.view", { session_id = sid }), filled(ctx.block_id) and ctx.block_id or nil)
  if rail == nil or rail.beside == nil or rail.ratio == nil or have <= 0 then
    return { fitted = false }
  end
  local ratio = math.max(0.02, math.min(0.8, rail.ratio * columns / have))
  rex.session.resize_pane{ session_id = sid, direction = "horizontal", before_block_id = rail.rail, after_block_id = rail.beside, ratio = ratio }
  return { fitted = true, ratio = ratio }
end

-- reopen is tuios_reopen: pick a pane of the backend session and show it in
-- a new split, owned by the split, as a backend block. For a pane whose
-- block Rex did not bring back.
local function reopen(ctx, args)
  args = args or {}
  local session = filled(args.session) and args.session or backend_session()
  local window = args.window
  if not filled(window) then
    local listing = json_call({ "list-windows", "--all", "--json" })
    local shown = M.rex_blocks(listing)
    local items = {}
    for _, p in ipairs(listing.panes or {}) do
      if type(p) == "table" and p.session == session and filled(p.window_id) and not shown[p.window_id] then
        local title = filled(p.name) and p.name or filled(p.title) and p.title or p.window_id:sub(1, 8)
        items[#items + 1] = { id = p.window_id, title = one_line(title, 80), subtitle = filled(p.cwd) and home_path(p.cwd) or session, icon = "terminal" }
      end
    end
    if #items == 0 then
      error("Every pane of the tuios session " .. session .. " shows in Rex.", 0)
    end
    local v, why, detail = rex.ui.pick{ title = "Open a pane again", placeholder = "Filter panes", items = items, confirm = "Open it here" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the pane as args: window.")
    end
    window = v
  end
  local r, err = M.split_beside(ctx, {
    anchor_id = filled(ctx.block_id) and ctx.block_id or nil, direction = "horizontal", side = "after", focus = true,
    layout = owned_block(session, window),
  })
  if r == nil then
    error("Rex could not open a split: " .. tostring(err), 0)
  end
  return { session = session, window = window, block_ids = r.block_ids }
end

-- M.rect_layout is a Rex layout for panes laid out as rectangles, each a
-- table with x, y, width, height and id. It cuts the set along a line that
-- no pane crosses, side by side first, so a tuios tiling comes back as the
-- same splits. A set with no such line, as floating panes give, is cut in
-- halves. block makes the block of one id.
function M.rect_layout(panes, block)
  if #panes == 1 then
    return block(panes[1].id)
  end
  local function cut(pos, size, split)
    local lo, hi = math.huge, -math.huge
    for _, p in ipairs(panes) do
      lo, hi = math.min(lo, p[pos]), math.max(hi, p[pos] + p[size])
    end
    local edges = {}
    for _, p in ipairs(panes) do
      if p[pos] > lo then
        edges[#edges + 1] = p[pos]
      end
    end
    table.sort(edges)
    for _, at in ipairs(edges) do
      local a, b, clean = {}, {}, true
      for _, p in ipairs(panes) do
        if p[pos] >= at then
          b[#b + 1] = p
        elseif p[pos] + p[size] <= at + 1 then
          a[#a + 1] = p
        else
          clean = false
          break
        end
      end
      if clean and #a > 0 and #b > 0 and hi > lo then
        return split((at - lo) / (hi - lo), M.rect_layout(a, block), M.rect_layout(b, block))
      end
    end
    return nil
  end
  local l = cut("x", "width", rex.layout.horizontal) or cut("y", "height", rex.layout.vertical)
  if l ~= nil then
    return l
  end
  local a, b = {}, {}
  for i, p in ipairs(panes) do
    if i <= math.ceil(#panes / 2) then
      a[#a + 1] = p
    else
      b[#b + 1] = p
    end
  end
  return rex.layout.horizontal(#a / #panes, M.rect_layout(a, block), M.rect_layout(b, block))
end

-- stale_blocks lists the placed Rex blocks that show an owned pane of
-- session that tuios no longer has: live maps the session's window ids.
local function stale_blocks(session, live)
  local out = {}
  local list = rex.call("session.list")
  for _, s in ipairs(type(list) == "table" and type(list.sessions) == "table" and list.sessions or {}) do
    local blocks = rex.call("session.list_blocks", { session_id = s.session_id })
    for _, b in ipairs(type(blocks) == "table" and type(blocks.blocks) == "table" and blocks.blocks or {}) do
      if type(b) == "table" and b.creator_name == terminal and b.placement == "placed" then
        local sess, window = block_pane(b.block_id)
        if sess == session and window ~= nil and not live[window] then
          out[#out + 1] = { session_id = s.session_id, block_id = b.block_id }
        end
      end
    end
  end
  return out
end

-- sync is tuios_sync: open each pane of the backend session that no Rex
-- block shows, in one new tab for each tuios workspace, laid out as tuios
-- lays them out. Then offer to close the blocks whose pane is gone.
local function sync(ctx, args)
  args = args or {}
  local session = filled(args.session) and args.session or backend_session()
  local shown = M.rex_blocks(json_call({ "list-windows", "--all", "--json" }))
  local ok, list = pcall(json_call, { "list-windows", "-s", session, "--json" })
  local windows = ok and type(list.windows) == "table" and list.windows or {}
  local live, spaces, order = {}, {}, {}
  for _, w in ipairs(windows) do
    if type(w) == "table" and filled(w.window_id) then
      live[w.window_id] = true
      if not shown[w.window_id] and w.minimized ~= true and w.scratch ~= true and w.exited ~= true and w.rail == nil then
        local ws = tonumber(w.workspace) or 1
        if spaces[ws] == nil then
          spaces[ws] = {}
          order[#order + 1] = ws
        end
        local p = spaces[ws]
        p[#p + 1] = { id = w.window_id, x = tonumber(w.x) or 0, y = tonumber(w.y) or 0, width = tonumber(w.width) or 1, height = tonumber(w.height) or 1 }
      end
    end
  end
  table.sort(order)
  local out = { session = session, opened = 0, closed = 0, kept = 0, window_ids = {} }
  for _, ws in ipairs(order) do
    local w, err = rex.session.new_window{
      layout = M.rect_layout(spaces[ws], function(id) return owned_block(session, id) end),
    }
    if w == nil then
      error("Rex could not open a tab: " .. tostring(err), 0)
    end
    out.opened = out.opened + #spaces[ws]
    out.window_ids[#out.window_ids + 1] = w.window_id
  end
  local stale = stale_blocks(session, live)
  if #stale == 0 then
    return out
  end
  local close = args.close
  if close == nil or close == "" then
    local n = #stale
    local v, why, detail = rex.ui.pick{
      title = n == 1 and "1 block shows a tuios pane that ended" or (n .. " blocks show a tuios pane that ended"),
      placeholder = "Close them or keep them",
      items = {
        { id = "close", title = "Close them", icon = "terminal" },
        { id = "keep", title = "Keep them", icon = "terminal" },
      },
    }
    if v == nil and why ~= "cancelled" and why ~= "no_client" and why ~= "unsupported" then
      unanswered(why, detail, "Give the answer as an arg: close=true or close=false.")
    end
    close = v == "close"
  end
  if close == true or close == "true" then
    for _, b in ipairs(stale) do
      if rex.call("block.close", { session_id = b.session_id, block_id = b.block_id }) ~= nil then
        out.closed = out.closed + 1
      end
    end
  end
  out.kept = #stale - out.closed
  return out
end

-- M.backend_actions are the actions of backend mode.
function M.backend_actions()
  local where = {
    session = { type = "string", description = "The tuios session for the pane. Without it: rex, or the backend session." },
    folder = { type = "string", description = "The folder the pane starts in. Without it: the folder of the focused block." },
  }
  return {
    {
      name = "tuios_split",
      title = "tuios: Split With a New Pane",
      description = "Open a new Rex split beside the focused block, with a new tuios pane in it. Close the split to end the pane.",
      keywords = "tuios split pane new right down backend",
      args = {
        type = "object",
        properties = {
          direction = { type = "string", enum = { "right", "left", "down", "up", "auto" }, description = "Where the split goes. Without it: right." },
          session = where.session, folder = where.folder,
        },
      },
      run = split,
    },
    {
      name = "tuios_new_tab",
      title = "tuios: New Tab With a New Pane",
      description = "Open a new Rex tab with a new tuios pane in it. Close the tab to end the pane.",
      keywords = "tuios tab window new pane backend",
      args = { type = "object", properties = { session = where.session, folder = where.folder } },
      run = new_tab,
    },
    {
      name = "tuios_detach_block",
      title = "tuios: Close the Block, Keep the Pane",
      description = "Close the focused Rex block. Its tuios pane keeps running. Open it again with tuios: Open a Pane Again.",
      keywords = "tuios detach close keep pane block",
      args = { type = "object", properties = { block = { type = "string", description = "The block. Without it: the focused block." } } },
      run = detach_block,
    },
    {
      name = "tuios_sync",
      title = "tuios: Sync Rex With the Backend Session",
      description = "Open each pane of the backend session that no Rex block shows, in a new tab laid out as in tuios. Then close or keep the blocks whose pane ended.",
      keywords = "tuios sync reopen restore panes layout backend",
      args = {
        type = "object",
        properties = {
          session = where.session,
          close = { type = "boolean", description = "Close the blocks whose pane ended. Without it: Rex asks." },
        },
      },
      run = sync,
    },
    {
      name = "tuios_reopen",
      title = "tuios: Open a Pane Again",
      description = "Pick a pane of the backend session that no Rex block shows, and open it in a new split.",
      keywords = "tuios reopen restore pane detach backend",
      args = {
        type = "object",
        properties = {
          session = where.session,
          window = { type = "string", description = "The pane's window id. Without it: Rex asks." },
        },
      },
      run = reopen,
    },
  }
end

-- Fleet: a host's session, a fan, a layout and a picture-in-picture view,
-- each opened in Rex as a tab, splits or a floating layer.

-- labelled is a layout block with a Rex block label.
local function labelled(node, label)
  if filled(label) and type(node) == "table" and type(node.block) == "table" then
    node.block.label = one_line(label, 120)
  end
  return node
end

-- M.tile lays out the layout nodes side by side in halves, then one above
-- the other, as tuios_mirror_session does.
function M.tile(nodes, side_by_side)
  if #nodes == 1 then
    return nodes[1]
  end
  local a, b = {}, {}
  for i, n in ipairs(nodes) do
    if i <= math.ceil(#nodes / 2) then
      a[#a + 1] = n
    else
      b[#b + 1] = n
    end
  end
  local split = side_by_side and rex.layout.horizontal or rex.layout.vertical
  return split(#a / #nodes, M.tile(a, not side_by_side), M.tile(b, not side_by_side))
end

-- M.workspace_panes groups the panes of a tuios list-windows -s answer by
-- workspace, as rectangles for M.rect_layout. Minimized, scratch, ended and
-- rail panes are left out. The second result is the workspaces in order.
function M.workspace_panes(listing)
  local spaces, order = {}, {}
  for _, w in ipairs(type(listing) == "table" and type(listing.windows) == "table" and listing.windows or {}) do
    if type(w) == "table" and filled(w.window_id) and w.minimized ~= true and w.scratch ~= true and w.exited ~= true and w.rail == nil then
      local ws = tonumber(w.workspace) or 1
      if spaces[ws] == nil then
        spaces[ws] = {}
        order[#order + 1] = ws
      end
      local name = filled(w.display_name) and w.display_name or w.name
      local p = spaces[ws]
      p[#p + 1] = { id = w.window_id, name = name, x = tonumber(w.x) or 0, y = tonumber(w.y) or 0, width = tonumber(w.width) or 1, height = tonumber(w.height) or 1 }
    end
  end
  table.sort(order)
  return spaces, order
end

-- host_rows is the host list of tuios hosts --json.
local function host_rows(list)
  if type(list) == "table" and type(list.hosts) == "table" then
    return list.hosts
  end
  return type(list) == "table" and list or {}
end

-- M.host_items are the rex.ui.pick rows of the hosts in tuios hosts --json.
function M.host_items(list)
  local items = {}
  for _, h in ipairs(host_rows(list)) do
    if type(h) == "table" and filled(h.host) then
      local sub
      if h.status == "up" then
        local n = tonumber(h.sessions) or 0
        sub = n .. (n == 1 and " session" or " sessions")
      else
        sub = "not up: " .. tostring(h.status):gsub("_", " ")
      end
      items[#items + 1] = { id = h.host, title = h.host, subtitle = sub, icon = "server" }
    end
  end
  return items
end

-- host_sessions lists the sessions of a host, from tuios ls --host --json.
local function host_sessions(host)
  local list = json_call({ "ls", "--host", host, "--json" })
  local rows = type(list.hosts) == "table" and list.hosts or list
  for _, e in ipairs(rows) do
    if type(e) == "table" and e.host == host then
      if filled(e.error) then
        error("tuios could not list the sessions on " .. host .. ": " .. e.error, 0)
      end
      return type(e.sessions) == "table" and e.sessions or {}
    end
  end
  return {}
end
-- inbox_kind says what an Inbox kind is, for the detail of a row.
local inbox_kind = {
  approval = "approval", plan = "plan", question = "question", ask = "question for you",
  mail = "mail", held_mail = "held mail", outbox = "mail to send", errored = "error",
  finished = "finished", resume = "to resume",
}

-- inbox_icon is the rex.ui icon of an Inbox kind.
local inbox_icon = {
  approval = "terminal", plan = "document", question = "person", ask = "person",
  mail = "document", held_mail = "document", outbox = "link", errored = "star",
  finished = "tag", resume = "clock",
}

-- M.needs_you are the Inbox kinds tuios_next goes to: an agent that waits
-- on the person, or that stopped on an error.
M.needs_you = { approval = true, plan = true, question = true, ask = true, errored = true }

-- shell_grant is what an action says when tuios refuses to take an act of
-- the person from Rex.
local shell_grant = "tuios takes answers from Rex only with respond_from_shell = true under [daemon] in tuios's config.toml. Restart the tuios daemon after you add it."

-- call_verb sends one verb to the tuios daemon with tuios call and returns
-- its reply. A refusal raises the daemon's message, and not_human raises
-- shell_grant.
local function call_verb(verb, params)
  local r, err = rex.exec({ M.program(), "call", verb, rex.json.encode(params) }, { timeout = 20 })
  if r == nil then
    error("tuios did not run: " .. tostring(err), 0)
  end
  local ok, v = pcall(rex.json.decode, r.stdout or "")
  if ok and type(v) == "table" and type(v.error) == "table" then
    if v.error.code == "not_human" then
      error(shell_grant .. " Nothing was sent.", 0)
    end
    error(tostring(v.error.message or v.error.code), 0)
  end
  if not r.ok or not ok or type(v) ~= "table" then
    error("tuios call " .. verb .. " failed: " .. one_line(r.stderr ~= "" and r.stderr or r.stdout, 200), 0)
  end
  return v
end

-- item_session is the session of an Inbox item as pane-view takes it:
-- HOST:SESSION for an item of a linked machine.
local function item_session(it)
  if filled(it.host) then
    return it.host .. ":" .. tostring(it.session)
  end
  return it.session
end

-- item_who is what to call the pane or the sender of an Inbox item.
local function item_who(it)
  if filled(it.name) then
    return one_line(it.name, 40)
  end
  if filled(it.window) then
    return it.window:sub(1, 8)
  end
  return inbox_kind[it.kind] or tostring(it.kind)
end

-- M.inbox_items turns the items of tuios list-attention --json into
-- rex.ui.pick rows, in the order tuios gives them. Each id is the item's id.
function M.inbox_items(items)
  local out = {}
  for _, it in ipairs(items) do
    local where = item_session(it) or ""
    out[#out + 1] = {
      id = it.id,
      title = item_who(it),
      subtitle = one_line(it.summary, 120),
      icon = inbox_icon[it.kind],
      detail = (inbox_kind[it.kind] or tostring(it.kind)) .. ", " .. where .. ", " .. M.waited(it.since),
    }
  end
  return out
end

-- inbox_list reads the Inbox, and keeps the items whose kind is in kinds,
-- or every item when kinds is nil.
local function inbox_list(kinds)
  local list = json_call({ "list-attention", "--json" })
  local out = {}
  for _, it in ipairs(type(list.items) == "table" and list.items or {}) do
    if type(it) == "table" and filled(it.id) and (kinds == nil or kinds[it.kind]) then
      out[#out + 1] = it
    end
  end
  return out
end

-- ask_once puts one rex.ui.pick question. It returns the id picked, or nil
-- when the person closed it. Any other no-answer reason raises, with how.
local function ask_once(spec, how)
  local v, why, detail = rex.ui.pick(spec)
  if v == nil then
    if why == "cancelled" then
      return nil
    end
    unanswered(why, detail, how)
  end
  return v
end

-- show_item shows the pane of an Inbox item in Rex: the block that shows it
-- gets the focus, else a new split shows it.
local function show_item(ctx, it)
  if not filled(it.window) then
    error("This item has no pane to show.", 0)
  end
  return rail(ctx, { session = item_session(it), window = it.window })
end

-- dismiss_item closes an Inbox item, as the Inbox's dismiss does.
local function dismiss_item(it)
  if filled(it.host) then
    error("This item is on " .. it.host .. ". Close it in tuios there.", 0)
  end
  call_verb("dismiss-attention", { id = it.id })
  return { id = it.id, dismissed = true }
end

-- item_rows are the rows every Inbox item ends with: show its pane, and
-- close it.
local function item_rows(items, it)
  if filled(it.window) then
    items[#items + 1] = { id = "show", title = "Show the pane", icon = "terminal" }
  end
  if not filled(it.host) then
    items[#items + 1] = { id = "dismiss", title = "Close this item", icon = "tag" }
  end
  return items
end

-- answer_ask answers an ask-human question with one of its options. The
-- answer goes with the question's request id, so tuios refuses it when the
-- question was answered or closed in between.
local function answer_ask(ctx, it, args)
  local choice = args.answer
  if not filled(choice) then
    local items = {}
    for i, o in ipairs(type(it.options) == "table" and it.options or {}) do
      items[#items + 1] = { id = "answer:" .. tostring(o), title = one_line(o, 80), detail = tostring(i) }
    end
    local v = ask_once({
      title = item_who(it) .. ": " .. one_line(it.summary, 100),
      placeholder = "Filter the answers",
      confirm = "Send",
      items = item_rows(items, it),
    }, "Give the answer as args: id and answer.")
    if v == nil then
      return { answered = false, reason = "cancelled" }
    elseif v == "show" then
      return show_item(ctx, it)
    elseif v == "dismiss" then
      return dismiss_item(it)
    end
    choice = v:match("^answer:(.*)$")
  end
  if filled(it.host) then
    error(item_who(it) .. " asks on " .. it.host .. ". Answer it in tuios there.", 0)
  end
  local res = call_verb("answer-ask", { request_id = it.request_id, answer = choice })
  if res.applied ~= true then
    if filled(res.answer) then
      error(item_who(it) .. " has an answer already: " .. one_line(res.answer, 60) .. ". Nothing was sent.", 0)
    end
    error("The question of " .. item_who(it) .. " closed. Nothing was sent.", 0)
  end
  return { answered = true, id = it.id, answer = res.answer }
end

-- open_mail shows the messages of a mail item, newest first. A pick on a
-- message from a pane replies to it. The mail is marked read after a reply,
-- or with "Mark as read". Reading it here does not mark it read, so a
-- question closed with no answer leaves the mail in the Inbox.
local function open_mail(ctx, it, args)
  if filled(it.host) then
    if filled(it.window) then
      return show_item(ctx, it)
    end
    error("This mail is on " .. it.host .. ". Read it in tuios there.", 0)
  end
  local read = json_call({ "read-agent-messages", "-s", it.session, "-w", "human", "--thread", tostring(it.thread or 0), "--peek", "--json" })
  local msgs = type(read.messages) == "table" and read.messages or {}
  local items, by_id = {}, {}
  for i = #msgs, 1, -1 do
    local m = msgs[i]
    if type(m) == "table" and m.id ~= nil then
      local from = filled(m.from_label) and m.from_label or filled(m.from) and m.from or nil
      by_id[tostring(m.id)] = m
      items[#items + 1] = {
        id = filled(m.from) and ("reply:" .. tostring(m.id)) or "read",
        title = one_line(m.text, 100),
        subtitle = from and ("From " .. one_line(from, 40) .. ". Pick it to reply.") or "From a shell",
        icon = "document",
        detail = M.waited(m.sent_at),
      }
    end
  end
  items[#items + 1] = { id = "read", title = "Mark as read", icon = "tag" }
  if filled(it.window) then
    items[#items + 1] = { id = "show", title = "Show the pane", icon = "terminal" }
  end
  local v = args.reply_to and ("reply:" .. tostring(args.reply_to)) or ask_once({
    title = "Mail from " .. item_who(it),
    placeholder = "Filter the messages",
    confirm = "Open",
    items = items,
  }, "Give the reply as args: id, reply_to and text.")
  if v == nil then
    return { cancelled = true }
  elseif v == "show" then
    return show_item(ctx, it)
  elseif v == "read" then
    return dismiss_item(it)
  end
  local id = v:match("^reply:(.*)$")
  local m = by_id[id]
  if m == nil or not filled(m.from) then
    error("Message " .. tostring(id) .. " is not in this mail, or it has no sender to reply to.", 0)
  end
  local text = args.text
  if text == nil then
    local why, detail
    text, why, detail = rex.ui.input{ title = "Reply to " .. one_line(m.from_label or m.from, 40), placeholder = "Your reply", confirm = "Send" }
    if text == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the reply as args: id, reply_to and text.")
    end
  end
  if not filled(text) then
    return { replied = false, reason = "empty" }
  end
  run({ "send-agent-message", "-s", it.session, "-w", m.from, "--from", "human", "--reply-to", id, text })
  pcall(dismiss_item, it)
  return { replied = true, to = m.from, reply_to = tonumber(id) }
end

-- M.inbox_open does what an Inbox item asks for: answer the prompt of an
-- agent, answer a question, read and reply to mail, or show the pane.
function M.inbox_open(ctx, it, args)
  args = args or {}
  if (it.kind == "approval" or it.kind == "plan" or it.kind == "question") and filled(it.window) then
    if filled(it.host) then
      return answer(ctx, { window = it.host .. ":" .. it.session .. ":" .. it.window })
    end
    return answer(ctx, { window = it.window, session = it.session })
  elseif it.kind == "ask" and filled(it.request_id) then
    return answer_ask(ctx, it, args)
  elseif (it.kind == "mail" or it.kind == "held_mail") and it.thread ~= nil then
    return open_mail(ctx, it, args)
  end
  local v = args["do"] or ask_once({
    title = item_who(it) .. ": " .. one_line(filled(it.summary) and it.summary or inbox_kind[it.kind], 100),
    placeholder = "Filter",
    items = item_rows({}, it),
  }, "Give what to do as args: id and do (show or dismiss).")
  if v == nil then
    return { cancelled = true }
  elseif v == "show" then
    return show_item(ctx, it)
  elseif v == "dismiss" then
    return dismiss_item(it)
  end
  error("do is show or dismiss, not " .. tostring(v) .. ".", 0)
end

-- inbox is tuios_inbox: the Inbox of every session as a Rex question, with
-- no tuios client open. Each pick does what its item asks for. args.id
-- skips the list. tuios_mail is the same with only the mail.
local function inbox(ctx, args, kinds)
  args = args or {}
  local items = inbox_list(kinds)
  local it
  if filled(args.id) then
    for _, x in ipairs(items) do
      if x.id == args.id then
        it = x
      end
    end
    if it == nil then
      error("The Inbox has no item " .. args.id .. ". It closed, or someone answered it.", 0)
    end
  else
    if #items == 0 then
      error(kinds and "No mail waits for you." or "Nothing in the Inbox waits for you.", 0)
    end
    local v = ask_once({
      title = kinds and "Mail for you" or "Inbox",
      placeholder = "Filter the items",
      confirm = "Open",
      items = M.inbox_items(items),
    }, "Give the item as an arg: id, from tuios list-attention --json.")
    if v == nil then
      return { cancelled = true }
    end
    for _, x in ipairs(items) do
      if x.id == v then
        it = x
      end
    end
  end
  return M.inbox_open(ctx, it, args)
end

-- M.next_item is the Inbox item tuios_next goes to: the one that waited
-- longest of the kinds in M.needs_you, with a pane, on a machine tuios
-- hears from now.
function M.next_item(items)
  local best
  for _, it in ipairs(items) do
    if M.needs_you[it.kind] and filled(it.window) and it.stale ~= true then
      if best == nil or (tonumber(it.since) or 0) < (tonumber(best.since) or 0) then
        best = it
      end
    end
  end
  return best
end

-- next_waiting is tuios_next: show the agent that waited longest for you.
-- Rex focuses the block that shows it, or shows it in a new split.
local function next_waiting(ctx)
  local it = M.next_item(inbox_list(nil))
  if it == nil then
    error("No agent needs you.", 0)
  end
  local r = show_item(ctx, it)
  r.kind = it.kind
  return r
end

-- agent_items are the rex.ui.pick rows of the agent panes of this machine.
local function agent_items(listing)
  local out = {}
  for _, row in ipairs(M.pane_items(listing)) do
    local s, w = row.id:match("^(.-)\t(.*)$")
    for _, p in ipairs(listing.panes) do
      if p.session == s and p.window_id == w and filled(p.agent_state) and p.agent_state ~= "none" then
        out[#out + 1] = row
      end
    end
  end
  return out
end

-- pick_agent asks for an agent pane of this machine, unless args name one.
-- It returns the session and the window, or nil when the person closed it.
local function pick_agent(title, args, how)
  if filled(args.session) and filled(args.window) then
    return args.session, args.window
  end
  local items = agent_items(json_call({ "list-windows", "--all", "--json" }))
  if #items == 0 then
    error("No agent runs in a tuios pane on this machine.", 0)
  end
  local v = ask_once({ title = title, placeholder = "Filter the agents", items = items }, how)
  if v == nil then
    return nil
  end
  return v:match("^(.-)\t(.*)$")
end

-- M.task_stages are the stages a task card moves through.
M.task_stages = { "todo", "plan", "doing", "verify", "review", "shipped", "done" }

-- M.task_items are the rex.ui.pick rows of tuios task ls --json.
function M.task_items(list)
  local out = {}
  for _, t in ipairs(type(list) == "table" and type(list.tasks) == "table" and list.tasks or {}) do
    if type(t) == "table" and filled(t.id) then
      local detail = tostring(t.stage)
      if type(t.holder) == "table" then
        detail = detail .. ", held by " .. one_line(filled(t.holder.name) and t.holder.name or tostring(t.holder.window):sub(1, 8), 30)
      end
      out[#out + 1] = { id = t.id, title = one_line(t.title, 80), subtitle = one_line(t.preview, 120), icon = "tag", detail = t.id .. ", " .. detail }
    end
  end
  return out
end

local task_how = "Give the card and what to do as args: id and do (done, release, stage or claim), with stage or window."

-- task is tuios_task: pick a task card of the session, then mark it done,
-- let it go, move it to a stage, give it to a pane, or show the pane that
-- holds it.
local function task(ctx, args)
  args = args or {}
  local session = args.session
  if not filled(session) then
    local ok, s = pcall(M.session_of, ctx)
    session = ok and s or nil
  end
  local argv = { "task", "ls", "--json" }
  if filled(session) then
    with(argv, { "-s", session })
  end
  local list = json_call(argv)
  local card
  local id = args.id
  if not filled(id) then
    local items = M.task_items(list)
    if #items == 0 then
      error("The session has no task card. Add one with tuios task add.", 0)
    end
    id = ask_once({ title = "Task cards", placeholder = "Filter the cards", items = items }, task_how)
    if id == nil then
      return { cancelled = true }
    end
  end
  for _, t in ipairs(type(list.tasks) == "table" and list.tasks or {}) do
    if type(t) == "table" and t.id == id then
      card = t
    end
  end
  if card == nil then
    error("The session has no task card " .. tostring(id) .. ".", 0)
  end
  local held = type(card.holder) == "table" and filled(card.holder.window)
  local what = args["do"]
  if not filled(what) then
    local items = { { id = "done", title = "Mark it done", icon = "star" } }
    if held then
      items[#items + 1] = { id = "show", title = "Show the pane that holds it", icon = "terminal" }
      items[#items + 1] = { id = "release", title = "Let it go", icon = "tag" }
    else
      items[#items + 1] = { id = "claim", title = "Give it to an agent", icon = "person" }
    end
    items[#items + 1] = { id = "stage", title = "Move it to a stage", detail = tostring(card.stage), icon = "branch" }
    what = ask_once({ title = one_line(card.title, 80), placeholder = "Filter", items = items }, task_how)
    if what == nil then
      return { cancelled = true }
    end
  end
  local where = { "-s", card.session }
  if what == "done" or what == "release" then
    run(with({ "task", what, card.id }, where))
  elseif what == "show" then
    if not held then
      error("No pane holds " .. card.id .. ".", 0)
    end
    local s = filled(card.holder.session) and card.holder.session or card.session
    if filled(card.holder.host) then
      s = card.holder.host .. ":" .. s
    end
    return rail(ctx, { session = s, window = card.holder.window })
  elseif what == "stage" then
    local stage = args.stage
    if not filled(stage) then
      local items = {}
      for _, st in ipairs(M.task_stages) do
        items[#items + 1] = { id = st, title = st, detail = st == card.stage and "now" or nil }
      end
      stage = ask_once({ title = "Move " .. card.id .. " to", items = items }, task_how)
      if stage == nil then
        return { cancelled = true }
      end
    end
    run(with({ "task", "stage", card.id, stage }, where))
  elseif what == "claim" then
    local s, w = pick_agent("Give " .. card.id .. " to", { session = card.session, window = args.window }, task_how)
    if s == nil then
      return { cancelled = true }
    end
    run({ "task", "claim", card.id, "-w", w, "-s", s })
  else
    error("do is done, release, stage, claim or show, not " .. tostring(what) .. ".", 0)
  end
  return { id = card.id, ["do"] = what }
end

local checkpoint_how = "Give the pane and the checkpoint as args: session, window and n."

-- checkpoint is tuios_checkpoint: pick an agent, pick one of its
-- checkpoints, and restore its files to how they were at the end of that
-- turn. Rex asks once more before it changes files.
local function checkpoint(ctx, args)
  args = args or {}
  local s, w = pick_agent("Restore the files of", args, checkpoint_how)
  if s == nil then
    return { cancelled = true }
  end
  local list = json_call({ "checkpoint", "list", "-s", s, "-w", w, "--json" })
  local cps = type(list.checkpoints) == "table" and list.checkpoints or {}
  local n = args.n and tostring(args.n) or nil
  if n == nil then
    if #cps == 0 then
      error("This agent has no checkpoint yet. tuios takes one at the end of each turn.", 0)
    end
    local items = {}
    for i = #cps, 1, -1 do
      local c = cps[i]
      items[#items + 1] = {
        id = tostring(c.n),
        title = one_line(filled(c.label) and c.label or ("Turn " .. tostring(c.turn)), 80),
        subtitle = c.kind == "safety" and "Before a restore" or ("Turn " .. tostring(c.turn) .. (filled(c.state) and (", " .. c.state) or "")),
        icon = "clock",
        detail = M.waited(c.at),
      }
    end
    n = ask_once({ title = "Pick a checkpoint", placeholder = "Filter the turns", items = items }, checkpoint_how)
    if n == nil then
      return { cancelled = true }
    end
    local sure = ask_once({
      title = "Restore checkpoint " .. n .. "? The files in " .. home_path(tostring(list.worktree)) .. " change.",
      items = {
        { id = "yes", title = "Restore the files", icon = "clock" },
        { id = "no", title = "Keep the files as they are" },
      },
    }, checkpoint_how)
    if sure ~= "yes" then
      return { cancelled = true }
    end
  end
  local r = json_call({ "checkpoint", "restore", n, "-s", s, "-w", w, "--json" })
  return { session = s, window = w, n = tonumber(n), restored = r.restored ~= false }
end

-- M.review_bounds is where the review layer sits in the window.
M.review_bounds = { 0.06, 0.06, 0.88, 0.88 }

local review_how = "Give the pane and what to do as args: session, window and do (read, note or send), with note."

-- review is tuios_review: pick an agent, then read what it changed in a
-- floating layer, leave a note on a line of it, or send the notes to the
-- agent, which reads them when its turn ends.
local function review(ctx, args)
  args = args or {}
  local s, w = pick_agent("Review the changes of", args, review_how)
  if s == nil then
    return { cancelled = true }
  end
  local what = args["do"]
  if not filled(what) then
    what = ask_once({
      title = "Review",
      items = {
        { id = "read", title = "Read the changes", icon = "code" },
        { id = "note", title = "Leave a note on a line", icon = "document" },
        { id = "send", title = "Send the notes to the agent", icon = "person" },
      },
    }, review_how)
    if what == nil then
      return { cancelled = true }
    end
  end
  if what == "read" then
    local stat = json_call({ "review", s, "-w", w, "--stat", "--json" })
    if type(stat.files) ~= "table" or #stat.files == 0 then
      error("This agent changed no file. Nothing to review.", 0)
    end
    local layer, err = rex.session.new_layer{
      session_id = session_of(ctx),
      bounds = M.review_bounds,
      focus = true,
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        label = "tuios review",
        options = {
          command = { "/bin/sh", "-c", '"$0" review "$1" -w "$2" --origins | less -Rc', M.program(), s, w },
          shell = "none",
        },
      },
    }
    if layer == nil then
      error("Rex could not open the review: " .. tostring(err), 0)
    end
    return { session = s, window = w, block_ids = layer.block_ids }
  elseif what == "note" then
    local note = args.note
    if note == nil then
      local why, detail
      note, why, detail = rex.ui.input{ title = "Note", placeholder = "FILE:LINE and the note, such as main.go:12 use a constant", confirm = "Leave the note" }
      if note == nil then
        if why == "cancelled" then
          return { cancelled = true }
        end
        unanswered(why, detail, review_how)
      end
    end
    local at, text = tostring(note):match("^%s*(%S+:%d+)%s+(.-)%s*$")
    if at == nil or text == "" then
      error("A note is FILE:LINE and the text, such as main.go:12 use a constant.", 0)
    end
    run({ "review", "note", at, text, "-s", s, "-w", w })
    return { session = s, window = w, noted = at }
  elseif what == "send" then
    run({ "review", "send", "-s", s, "-w", w })
    return { session = s, window = w, sent = true }
  end
  error("do is read, note or send, not " .. tostring(what) .. ".", 0)
end

-- host_open is tuios_host_open: a session on a host of tuios's [hosts]
-- table, opened as one Rex tab for each of its workspaces. Each block shows
-- one pane through the link, with tuios pane-view -s HOST:SESSION.
local function host_open(ctx, args)
  args = args or {}
  local host, session = args.host, args.session
  if not filled(host) and filled(session) and session:find(":", 1, true) then
    host, session = session:match("^([^:]*):(.*)$")
  end
  local hosts = json_call({ "hosts", "--json" })
  if not filled(host) then
    local items = M.host_items(hosts)
    if #items == 0 then
      error("tuios has no host. Add one with tuios hosts add, then run this again.", 0)
    end
    host = ask_once({ title = "Open a session on a host", placeholder = "Filter hosts", items = items, confirm = "Pick a session" }, "Give the host as an arg: host.")
    if host == nil then
      return { cancelled = true }
    end
  end
  local row
  for _, h in ipairs(host_rows(hosts)) do
    if type(h) == "table" and h.host == host then
      row = h
    end
  end
  if row == nil then
    error("tuios has no host named " .. host .. ". Run tuios hosts to see the hosts.", 0)
  end
  if row.status ~= "up" then
    error("The link to " .. host .. " is not up: " .. tostring(row.status):gsub("_", " ") .. ". Nothing was opened. Run tuios hosts to see why.", 0)
  end
  if not filled(session) then
    local items = {}
    for _, s in ipairs(host_sessions(host)) do
      if type(s) == "table" and filled(s.name) then
        local n = tonumber(s.window_count) or 0
        items[#items + 1] = { id = s.name, title = filled(s.display_name) and s.display_name or s.name, subtitle = n .. (n == 1 and " pane" or " panes"), icon = "terminal" }
      end
    end
    if #items == 0 then
      error(host .. " has no tuios session. Start one with tuios new --host " .. host .. " -d, then run this again.", 0)
    end
    session = ask_once({ title = "Open a session on " .. host, placeholder = "Filter sessions", items = items, confirm = "Open it in Rex" }, "Give the session as an arg: session.")
    if session == nil then
      return { cancelled = true }
    end
  end
  local target = host .. ":" .. session
  local spaces, order = M.workspace_panes(json_call({ "list-windows", "-s", target, "--json" }))
  if #order == 0 then
    error("The session " .. target .. " has no pane to show.", 0)
  end
  local out = { host = host, session = session, window_ids = {}, block_ids = {} }
  for _, ws in ipairs(order) do
    local label = target
    if #order > 1 then
      label = target .. " " .. ws
    end
    local w, err = rex.session.new_window{
      window_label = label,
      layout = M.rect_layout(spaces[ws], function(id)
        for _, p in ipairs(spaces[ws]) do
          if p.id == id then
            return labelled(pane_block(target, id), p.name)
          end
        end
        return pane_block(target, id)
      end),
    }
    if w == nil then
      error("Rex could not open a tab: " .. tostring(err), 0)
    end
    out.window_ids[#out.window_ids + 1] = w.window_id
    for _, b in ipairs(type(w.block_ids) == "table" and w.block_ids or {}) do
      out.block_ids[#out.block_ids + 1] = b
    end
  end
  return out
end

-- M.fan_max is the most agents tuios_fan starts in one tab.
M.fan_max = 8

-- agent_window is the pane of a fan session to show: the first pane with an
-- agent, else the first pane.
local function agent_window(session)
  local first
  for _, w in ipairs(json_call({ "list-windows", "-s", session, "--json" }).windows or {}) do
    if type(w) == "table" and filled(w.window_id) and w.exited ~= true then
      if filled(w.agent_state) and w.agent_state ~= "none" then
        return w.window_id
      end
      first = first or w.window_id
    end
  end
  return first
end

-- fan is tuios_fan: tuios fan in the folder of the focused block, then one
-- new Rex tab with a split for each agent. Each block shows the agent's
-- pane and has the branch as its label.
local function fan(ctx, args)
  args = args or {}
  local prompt = args.prompt
  if not filled(prompt) then
    local v, why, detail = rex.ui.input{ title = "Fan out a prompt", placeholder = "The prompt that each agent gets", confirm = "Next" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the prompt as an arg: prompt.")
    end
    prompt = v
  end
  local count = tonumber(args.count)
  if count == nil then
    local items = {}
    for n = 2, 4 do
      items[#items + 1] = { id = tostring(n), title = n .. " agents", icon = "branch" }
    end
    local v = ask_once({ title = "How many agents", items = items, confirm = "Start them" }, "Give the count as an arg: count.")
    if v == nil then
      return { cancelled = true }
    end
    count = tonumber(v)
  end
  if count == nil or count < 1 or count > M.fan_max or count ~= math.floor(count) then
    error("count is a whole number from 1 to " .. M.fan_max .. ", not " .. tostring(args.count) .. ".", 0)
  end
  local dir = M.folder_arg(args.folder) or block_cwd(ctx.block_id)
  if dir == nil then
    error("Rex does not know the folder of the focused block. Give the folder of the repository as an arg: folder.", 0)
  end
  local agent = filled(args.agent) and args.agent or opts.harness
  local res = json_call({ "fan", "--agent", agent, "--json", "--", tostring(count), prompt }, { cwd = dir, timeout = 25 })
  local nodes = {}
  local out = { group = res.group, sessions = {}, block_ids = {} }
  for _, s in ipairs(type(res.sessions) == "table" and res.sessions or {}) do
    if type(s) == "table" and filled(s.session) then
      out.sessions[#out.sessions + 1] = s.session
      local win = agent_window(s.session)
      if win ~= nil then
        nodes[#nodes + 1] = labelled(pane_block(s.session, win), filled(s.branch) and s.branch or s.session)
      end
    end
  end
  if #nodes == 0 then
    error("tuios fan started no agent that Rex can show.", 0)
  end
  local w, err = rex.session.new_window{ window_label = filled(res.group) and res.group or "fan", layout = M.tile(nodes, true) }
  if w == nil then
    error("Rex could not open a tab: " .. tostring(err), 0)
  end
  out.window_id, out.block_ids = w.window_id, w.block_ids
  return out
end

-- layout_load is tuios_layout_load: a saved tuios layout as a new Rex tab.
-- Each pane of the layout that is not minimized is a new tuios pane of the
-- backend session, in its folder and with its name, in a block where the
-- layout puts it.
local function layout_load(ctx, args)
  args = args or {}
  local name = args.layout
  if not filled(name) then
    local items = {}
    for _, t in ipairs(json_call({ "layout", "list", "--json" })) do
      if type(t) == "table" and filled(t.name) then
        local n = tonumber(t.windows) or 0
        items[#items + 1] = { id = t.name, title = t.name, subtitle = n .. (n == 1 and " pane" or " panes"), icon = "document" }
      end
    end
    if #items == 0 then
      error("tuios has no saved layout. Save one with tuios layout save NAME, then run this again.", 0)
    end
    name = ask_once({ title = "Open a tuios layout", placeholder = "Filter layouts", items = items, confirm = "Open it in a new tab" }, "Give the layout as an arg: layout.")
    if name == nil then
      return { cancelled = true }
    end
  end
  local t = json_call({ "layout", "export", name, "--json" })
  local session = filled(args.session) and args.session or backend_session()
  local panes, byid = {}, {}
  for i, w in ipairs(type(t.windows) == "table" and t.windows or {}) do
    if type(w) == "table" and w.minimized ~= true then
      local p = { id = i, x = tonumber(w.x) or 0, y = tonumber(w.y) or 0, width = tonumber(w.width) or 1, height = tonumber(w.height) or 1 }
      p.name = filled(w.custom_name) and w.custom_name or w.title
      p.cwd = M.local_dir(expand_home(w.working_dir or ""))
      panes[#panes + 1] = p
      byid[i] = p
    end
  end
  if #panes == 0 then
    error("The layout " .. name .. " has no pane that shows.", 0)
  end
  local w, err = rex.session.new_window{
    window_label = name,
    layout = M.rect_layout(panes, function(id)
      local p = byid[id]
      return labelled(M.backend_block(session, p.cwd, p.name), p.name)
    end),
  }
  if w == nil then
    error("Rex could not open a tab: " .. tostring(err), 0)
  end
  return { layout = name, session = session, panes = #panes, window_id = w.window_id, block_ids = w.block_ids }
end

M.pip_label = "tuios pip"

-- M.pip_bounds are the bounds of the picture-in-picture layer, as fractions
-- of the window, for each corner that [pip] corner takes.
M.pip_bounds = {
  ["bottom-right"] = { 0.6, 0.6, 0.38, 0.36 },
  ["bottom-left"] = { 0.02, 0.6, 0.38, 0.36 },
  ["top-right"] = { 0.6, 0.04, 0.38, 0.36 },
  ["top-left"] = { 0.02, 0.04, 0.38, 0.36 },
}

-- pip_blocks are the blocks of the session that show a picture-in-picture
-- view.
local function pip_blocks(session_id)
  local out = {}
  local blocks = rex.call("session.list_blocks", { session_id = session_id })
  for _, b in ipairs(type(blocks) == "table" and type(blocks.blocks) == "table" and blocks.blocks or {}) do
    if type(b) == "table" and b.label == M.pip_label and b.placement == "placed" then
      out[#out + 1] = b.block_id
    end
  end
  return out
end

-- pip is tuios_pip: show a tuios pane in a small floating layer in a corner
-- of the Rex tab, over the other blocks. A second view replaces the first.
-- off = true closes it.
local function pip(ctx, args)
  args = args or {}
  local sid = session_of(ctx)
  local old = filled(sid) and pip_blocks(sid) or {}
  local function close_old()
    for _, b in ipairs(old) do
      rex.call("block.close", { session_id = sid, block_id = b })
    end
  end
  if args.off == true or args.off == "true" then
    close_old()
    return { closed = #old }
  end
  local corner = filled(args.corner) and args.corner or "bottom-right"
  local bounds = M.pip_bounds[corner]
  if bounds == nil then
    error("corner is bottom-right, bottom-left, top-right or top-left, not " .. tostring(corner) .. ".", 0)
  end
  local session, window = args.session, args.window
  if not (filled(session) and filled(window)) then
    local items = M.pane_items(json_call({ "list-windows", "--all", "--json" }))
    if #items == 0 then
      error("tuios has no pane on this machine. Start tuios, then run this again.", 0)
    end
    local v = ask_once({ title = "Watch a tuios pane", placeholder = "Filter panes", items = items, confirm = "Watch it in a corner" }, "Give the pane as args: session and window.")
    if v == nil then
      return { cancelled = true }
    end
    session, window = v:match("^(.-)\t(.*)$")
  end
  close_old()
  local r, err = rex.session.new_layer{ bounds = bounds, focus = false, layout = labelled(pane_block(session, window), M.pip_label) }
  if r == nil then
    error("Rex could not open the view: " .. tostring(err), 0)
  end
  return { session = session, window = window, layer_id = r.layer_id, block_ids = r.block_ids, replaced = #old }
end

-- cp is tuios_cp: tuios cp in a new split under the focused block. The split
-- stays open when the copy ends, so the person reads the result, and the
-- copy's status record shows its progress on the tab.
local function cp(ctx, args)
  args = args or {}
  local src, dst = args.src, args.dst
  local dir = block_cwd(ctx.block_id)
  if not filled(src) then
    local v, why, detail = rex.ui.input{ title = "Copy with tuios cp", placeholder = "What to copy: a path, or HOST:PATH", value = dir, confirm = "Next" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the source as an arg: src.")
    end
    src = v
  end
  if not filled(dst) then
    local items = {}
    local ok, hosts = pcall(json_call, { "hosts", "--json" })
    for _, h in ipairs(ok and host_rows(hosts) or {}) do
      if type(h) == "table" and filled(h.host) and h.status == "up" then
        items[#items + 1] = { id = h.host .. ":", title = h.host, subtitle = "The receive folder on " .. h.host, icon = "server" }
      end
    end
    items[#items + 1] = { id = "local:", title = "This machine", subtitle = "The receive folder here", icon = "folder" }
    local v, why, detail = rex.ui.pick{ title = "Copy " .. src .. " to", placeholder = "Pick a machine, or type HOST:PATH", items = items, allow_other = true, confirm = "Copy" }
    if v == nil then
      if why == "cancelled" then
        return { cancelled = true }
      end
      unanswered(why, detail, "Give the destination as an arg: dst.")
    end
    dst = type(v) == "table" and v.text or v
  end
  local cmd = { M.program(), "cp" }
  if filled(args.rate) then
    cmd[#cmd + 1] = "--bwlimit"
    cmd[#cmd + 1] = tostring(args.rate)
  end
  cmd[#cmd + 1] = "--"
  cmd[#cmd + 1] = src
  cmd[#cmd + 1] = dst
  local options = { command = cmd, shell = "none", exit = { on_completion = false } }
  if filled(dir) then
    options.cwd = dir
  end
  local r, err = M.split_beside(ctx, {
    anchor_id = filled(ctx.block_id) and ctx.block_id or nil, direction = "vertical", side = "after", focus = false,
    layout = labelled(rex.layout.block{ flavor = "com.superlogical.terminal.shell", options = options }, "tuios cp"),
  })
  if r == nil then
    error("Rex could not open a split: " .. tostring(err), 0)
  end
  return { src = src, dst = dst, block_ids = r.block_ids }
end

-- M.fleet_actions are the actions that open a host's session, a fan, a
-- layout, a picture-in-picture view or a copy in Rex.
function M.fleet_actions()
  local pane = {
    session = { type = "string", description = "The pane's session. Needs window." },
    window = { type = "string", description = "The pane's window id. Needs session." },
  }
  return {
    {
      name = "tuios_host_open",
      title = "tuios: Open a Session on a Host",
      description = "Pick a host of tuios hosts and one of its sessions. Rex opens one tab for each workspace, with a split for each pane.",
      keywords = "tuios host remote machine session open tabs ssh",
      args = {
        type = "object",
        properties = {
          host = { type = "string", description = "The host, as tuios hosts names it. Without it: Rex asks." },
          session = { type = "string", description = "The session on the host, or HOST:SESSION. Without it: Rex asks." },
        },
      },
      run = host_open,
    },
    {
      name = "tuios_fan",
      title = "tuios: Fan Out a Prompt",
      description = "Start several agents on one prompt, each in its own worktree of the focused block's repository. Rex opens one tab with a split for each agent.",
      keywords = "tuios fan agents worktree parallel attempts prompt",
      args = {
        type = "object",
        properties = {
          prompt = { type = "string", description = "The prompt that each agent gets. Without it: Rex asks." },
          count = { type = "number", description = "How many agents, 1 to " .. M.fan_max .. ". Without it: Rex asks." },
          agent = { type = "string", description = "The agent, as you type it at a shell. Without it: " .. tostring(opts.harness) .. "." },
          folder = { type = "string", description = "A folder in the repository. Without it: the folder of the focused block." },
        },
      },
      run = fan,
    },
    {
      name = "tuios_layout_load",
      title = "tuios: Open a Layout in a New Tab",
      description = "Pick a saved tuios layout. Rex opens a new tab with a new tuios pane for each of its panes, in its folder and with its name.",
      keywords = "tuios layout template load open tab panes",
      args = {
        type = "object",
        properties = {
          layout = { type = "string", description = "The layout, as tuios layout list names it. Without it: Rex asks." },
          session = { type = "string", description = "The tuios session for the new panes. Without it: rex, or the backend session." },
        },
      },
      run = layout_load,
    },
    {
      name = "tuios_pip",
      title = "tuios: Watch a Pane in a Corner",
      description = "Show a tuios pane in a small floating view in a corner of the tab. A second pane replaces the first. Run it with off to close the view.",
      keywords = "tuios pip picture watch float corner pane",
      args = {
        type = "object",
        properties = {
          session = pane.session, window = pane.window,
          corner = { type = "string", enum = { "bottom-right", "bottom-left", "top-right", "top-left" }, description = "The corner. Without it: bottom-right." },
          off = { type = "boolean", description = "Close the view." },
        },
      },
      run = pip,
    },
    {
      name = "tuios_cp",
      title = "tuios: Copy Files",
      description = "Copy a file or a folder with tuios cp, to or from a host of tuios hosts. The copy runs in a new split, and its progress shows on the tab.",
      keywords = "tuios cp copy files transfer host upload download",
      args = {
        type = "object",
        properties = {
          src = { type = "string", description = "What to copy: a path, or HOST:PATH. Without it: Rex asks." },
          dst = { type = "string", description = "Where to copy it: HOST:, HOST:PATH or a path. Without it: Rex asks." },
          rate = { type = "string", description = "At most this many bytes a second, such as 500K or 5M." },
        },
      },
      run = cp,
    },
  }
end

-- check is tuios_check: which tuios the actions run, its version, the
-- focused pane's session, whether Start an Agent finds its agent, and
-- whether the actions Rex loaded are the ones that tuios lists now.
-- M.startup_command is the Startup command of the Rex app that makes each
-- new Rex block a tuios pane of the backend session: pane-view --new, with
-- the full path of tuios, since the shell Rex starts may not find it.
function M.startup_command(prog, session)
  local function word(s)
    if s:match("^[%w/._%-+:@]+$") then
      return s
    end
    return "'" .. s:gsub("'", "'\\''") .. "'"
  end
  local cmd = word(prog) .. " pane-view --new"
  if filled(session) and session ~= M.backend_session then
    cmd = cmd .. " -s " .. word(session)
  end
  return cmd
end

-- set_startup is tuios_check fix=true in backend mode: it sets the Startup
-- command of the Rex app that asked, and says in out what it did.
local function set_startup(ctx, out)
  if backend_opts() == nil then
    out.startup_note = "Backend mode is off, so the Startup command stays as it is."
    return
  end
  if not app_asked(ctx) then
    out.startup_set = false
    out.startup_note = "No Rex app asked for the check, so the Startup command stays as it is. Set it to "
      .. out.startup_command .. " in Settings > Terminal > Shell, or run tuios_check fix=true from the Rex palette."
    return
  end
  local ok, err = pcall(rex.client.queue, "client.setting.terminal.shell.command", { value = out.startup_command })
  out.startup_set = ok
  if not ok then
    out.startup_note = "Rex did not set the Startup command: " .. tostring(err)
  end
end

local function check(ctx, args)
  args = args or {}
  local out = { tuios = M.program(), lua_version = M.version, actions = loaded.count or 0 }
  if backend_opts() ~= nil then
    out.startup_command = M.startup_command(M.program(), backend_session())
  end
  if args.fix == true or args.fix == "true" then
    set_startup(ctx, out)
  end
  local r = run({ "--version" })
  out.version = (r.stdout or ""):match("^%s*([^\n]-)%s*\n") or (r.stdout or ""):match("^%s*(.-)%s*$")
  if loaded.note ~= nil then
    out.actions_note = loaded.note
  else
    local now = M.list()
    if now ~= nil then
      out.actions_current = signature(now.actions) == loaded.signature
    end
  end
  if loaded.keys ~= nil then
    out.keys_note = loaded.keys
  end
  out.prefix_keys = loaded.prefix_keys
  out.prefix_note = loaded.prefix_note
  out.key_clash = loaded.key_clash
  if loaded.config_note ~= nil then
    out.config_note = loaded.config_note
  end
  if loaded.clash ~= nil then
    out.clash_note = loaded.clash
  end
  local ok, s, why = pcall(M.session_of, ctx)
  if ok then
    out.session, out.session_note = s, why
  else
    out.session_note = tostring(s)
  end
  -- Whether Start an Agent would find its agent: the daemon answers for
  -- the PATH start-agent looks on, its own when Rex's lacks it.
  out.agent = opts.harness
  local rok, rr = pcall(run, { "call", "agent-readiness", rex.json.encode({ harnesses = { opts.harness } }) })
  if not rok then
    out.agent_note = tostring(rr)
  else
    local ans = rex.json.decode(rr.stdout)
    for _, a in ipairs((type(ans) == "table" and ans.agents) or {}) do
      out.agent_installed = a.installed == true
    end
    if out.agent_installed == nil then
      out.agent_note = "tuios does not know a harness named " .. tostring(opts.harness)
    end
  end
  return out
end

-- M.rex_name is the Rex action name of a tuios action: tuios_<action>. A
-- user action, user:NAME, is tuios_user_<NAME> with each dash an underscore,
-- since a Rex action name has only lowercase letters, digits and
-- underscores. It is nil for a name Rex cannot take.
function M.rex_name(name)
  local own = name:match("^user:(.+)$")
  local rexname = "tuios_" .. name
  if own ~= nil then
    rexname = "tuios_user_" .. own:gsub("-", "_")
  end
  if rexname:match("^[a-z0-9_]+$") then
    return rexname
  end
  return nil
end

-- M.actions builds the actions setup defines from list, the answer of tuios
-- actions --json, or from the fallback when list is nil: one per tuios
-- action, then Start an Agent and the check. The new_agent action is not
-- one of its own: Start an Agent opens its sheet. The second result names
-- the actions left out because another one has their Rex name, such as
-- user:a-b after user:a_b.
function M.actions(list)
  local rows = fallback
  if list ~= nil then
    rows = list.actions
  end
  local out, seen, clash = {}, {
    tuios_start_agent = true, tuios_switch_session = true, tuios_open_pane = true,
    tuios_mirror_session = true, tuios_answer = true, tuios_rail = true, tuios_check = true,
    tuios_inbox = true, tuios_next = true, tuios_mail = true, tuios_task = true,
    tuios_checkpoint = true, tuios_review = true,
    tuios_key = true, tuios_paste_buffer = true, tuios_theme = true,
  }, {}
  for _, a in ipairs(rows) do
    local name = type(a) == "table" and type(a.name) == "string" and a.name or ""
    local rexname = name ~= "" and M.rex_name(name) or nil
    if rexname ~= nil and seen[rexname] then
      clash[#clash + 1] = name
    elseif rexname ~= nil and name ~= "new_agent" then
      seen[rexname] = true
      local title = type(a.title) == "string" and a.title ~= "" and a.title or name
      local category = type(a.category) == "string" and a.category or ""
      -- A user action's label is the person's own words, kept as written.
      if a.user ~= true then
        title = M.title_case(title)
      end
      out[#out + 1] = {
        name = rexname,
        title = "tuios: " .. title,
        description = type(a.description) == "string" and a.description or title,
        keywords = ("tuios " .. category:lower() .. " " .. name:gsub("[_:-]", " ")),
        run = client_action(name),
      }
    end
  end
  out[#out + 1] = {
    name = "tuios_start_agent",
    title = "tuios: Start an Agent",
    description = "Start an agent in a new tuios pane and focus it. Rex asks for the agent, the folder and the first prompt.",
    keywords = "tuios agent start new claude codex",
    args = start_args(list and list.harnesses),
    run = start_agent,
  }
  out[#out + 1] = {
    name = "tuios_switch_session",
    title = "tuios: Switch or Attach a Session",
    description = "Pick a tuios session, or type a new name. The tuios client in the focused pane switches to it, or a new Rex window attaches it.",
    keywords = "tuios session switch attach open new",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The session to show. Without it: Rex asks." },
        create = { type = "boolean", description = "Create the session when it does not exist." },
      },
    },
    run = switch_session,
  }
  out[#out + 1] = {
    name = "tuios_open_pane",
    title = "tuios: Show a Pane Here",
    description = "Pick a tuios pane on this machine and show it in a new Rex split, with tuios pane-view. The pane keeps running when the split closes.",
    keywords = "tuios pane show view split open",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The pane's session. Needs window." },
        window = { type = "string", description = "The pane: its id or its name. Needs session." },
      },
    },
    run = open_pane,
  }
  out[#out + 1] = {
    name = "tuios_mirror_session",
    title = "tuios: Mirror a Session",
    description = "Open a new Rex window with one split for each pane of a tuios session, each shown with tuios pane-view.",
    keywords = "tuios session mirror panes window view",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The session. Without it: the one in the focused pane, else Rex asks." },
      },
    },
    run = mirror_session,
  }
  out[#out + 1] = {
    name = "tuios_answer",
    title = "tuios: Answer an Agent",
    description = "Pick an agent that waits on an approval or a question, read its prompt, and send the answer you pick.",
    keywords = "tuios agent answer approve allow deny respond question waiting",
    args = answer_args,
    run = answer,
  }
  out[#out + 1] = {
    name = "tuios_inbox",
    title = "tuios: Inbox",
    description = "Pick an item of the tuios Inbox: answer an agent or a question, read and reply to mail, or show the pane. No tuios client needs to be open.",
    keywords = "tuios inbox attention agents waiting answer mail question approval",
    args = {
      type = "object",
      properties = {
        id = { type = "string", description = "The item, by the id tuios list-attention --json prints. Without it: Rex asks." },
        answer = { type = "string", description = "For a question: the option to send." },
        ["do"] = { type = "string", enum = { "show", "dismiss" }, description = "For an item with no answer: show its pane, or close it." },
      },
    },
    run = function(ctx, args)
      return inbox(ctx, args, nil)
    end,
  }
  out[#out + 1] = {
    name = "tuios_next",
    title = "tuios: Go to the Agent That Needs You",
    description = "Show the agent that waited longest for you. Rex focuses the block that shows it, or shows it in a new split.",
    keywords = "tuios next agent waiting needs attention go",
    run = next_waiting,
  }
  out[#out + 1] = {
    name = "tuios_mail",
    title = "tuios: Mail for You",
    description = "Pick mail that agents sent you, read it, and reply. No tuios client needs to be open.",
    keywords = "tuios mail message reply agents inbox",
    args = {
      type = "object",
      properties = {
        id = { type = "string", description = "The mail item, by the id tuios list-attention --json prints." },
        reply_to = { type = "number", description = "The message to reply to. Needs id." },
        text = { type = "string", description = "The reply. Needs reply_to." },
      },
    },
    run = function(ctx, args)
      return inbox(ctx, args, { mail = true, held_mail = true })
    end,
  }
  out[#out + 1] = {
    name = "tuios_task",
    title = "tuios: Task Cards",
    description = "Pick a task card of the session. Mark it done, let it go, move it to a stage, give it to an agent, or show the agent that holds it.",
    keywords = "tuios task card claim done stage agents work",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The session of the cards. Without it: the session of the focused pane." },
        id = { type = "string", description = "The card, such as t1." },
        ["do"] = { type = "string", enum = { "done", "release", "stage", "claim", "show" }, description = "What to do with the card." },
        stage = { type = "string", enum = M.task_stages, description = "With do=stage: the stage." },
        window = { type = "string", description = "With do=claim: the agent pane." },
      },
    },
    run = task,
  }
  out[#out + 1] = {
    name = "tuios_checkpoint",
    title = "tuios: Restore a Checkpoint",
    description = "Pick an agent and one of its turns. tuios puts the files back as they were at the end of that turn.",
    keywords = "tuios checkpoint restore undo turn agent files",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The agent's session. Needs window." },
        window = { type = "string", description = "The agent's pane. Needs session." },
        n = { type = "number", description = "The checkpoint, by the number tuios checkpoint list prints. Rex then does not ask again." },
      },
    },
    run = checkpoint,
  }
  out[#out + 1] = {
    name = "tuios_review",
    title = "tuios: Review an Agent's Changes",
    description = "Pick an agent. Read what it changed in a floating layer, leave a note on a line, or send the notes to the agent.",
    keywords = "tuios review diff changes notes agent",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The agent's session. Needs window." },
        window = { type = "string", description = "The agent's pane. Needs session." },
        ["do"] = { type = "string", enum = { "read", "note", "send" }, description = "Read the changes, leave a note, or send the notes." },
        note = { type = "string", description = "With do=note: FILE:LINE and the text." },
      },
    },
    run = review,
  }
  out[#out + 1] = {
    name = "tuios_rail",
    title = "tuios: Agents and Panes",
    description = "Pick an agent or a pane of this machine, with its state. Rex focuses the block that shows it, or shows it in a new split.",
    keywords = "tuios rail agents panes sidebar inbox state go",
    args = {
      type = "object",
      properties = {
        session = { type = "string", description = "The pane's session, or HOST:SESSION for a session on another machine. Needs window, or show." },
        window = { type = "string", description = "The pane's window id. Needs session." },
        show = { type = "string", description = "session: show the panes of session. new: a new pane of session. file: open file in editor. mail: the mail of session." },
        file = { type = "string", description = "With show=file: the file to open." },
        folder = { type = "string", description = "With show=file or show=new: the folder the pane starts in." },
        editor = { type = "string", description = "With show=file: the editor command as a JSON list. The default is vi." },
      },
    },
    run = rail,
  }
  out[#out + 1] = {
    name = "tuios_rail_view",
    title = "tuios: Show the Rail",
    description = "Show the tuios rail in a narrow split on the left. A click on a pane or an agent shows it in Rex.",
    keywords = "tuios rail sidebar agents panes sessions split",
    args = {
      type = "object",
      properties = {
        ratio = { type = "number", description = "The part of the window width that the rail gets. Without it: the rail width of the tuios config." },
        columns = { type = "number", description = "With have: set the rail that is there to this many columns." },
        have = { type = "number", description = "With columns: the columns the rail has now." },
      },
    },
    run = rail_view,
  }
  out[#out + 1] = {
    name = "tuios_paste_buffer",
    title = "tuios: Paste a Buffer",
    description = "Pick a tuios paste buffer and paste it into the focused block.",
    keywords = "tuios paste buffer clipboard yank copy",
    args = {
      type = "object",
      properties = {
        buffer = { type = "string", description = "The buffer name. Without it: Rex asks." },
      },
    },
    run = paste_buffer,
  }
  out[#out + 1] = {
    name = "tuios_theme",
    title = "tuios: Use a tuios Theme in Rex",
    description = "Import a tuios theme into Rex and give its colours to each block that shows a tuios pane. Without a theme: the theme that config.toml sets.",
    keywords = "tuios theme colours colors palette ghostty import appearance",
    args = {
      type = "object",
      properties = {
        theme = { type = "string", description = "The tuios theme, as tuios list-themes gives it. Without it: the theme that config.toml sets." },
      },
    },
    run = use_theme,
  }
  out[#out + 1] = {
    name = "tuios_key",
    title = "tuios: Run a Key Action",
    description = "Run one tuios key action for the focused block, as the keys of the tuios mode do.",
    keywords = "tuios key prefix action run",
    args = {
      type = "object",
      properties = {
        action = { type = "string", description = "The tuios action name, as tuios keybinds list gives it." },
      },
      required = { "action" },
    },
    run = run_key,
  }
  out[#out + 1] = {
    name = "tuios_check",
    title = "tuios: Check the Rex Integration",
    description = "Say which tuios the actions run, its version, the session of the focused pane, and whether Rex has the actions that tuios lists.",
    keywords = "tuios check doctor integration path startup",
    args = {
      type = "object",
      properties = {
        fix = { type = "boolean", description = "In backend mode: set the Startup command of the Rex app, so each new block is a tuios pane." },
      },
    },
    run = check,
  }
  return out, clash
end

-- M.setup defines the actions, and binds the keys given in o.keys, such as
-- { tuios_prefix_inbox = "cmd+shift+a" }, or "suggested" (see
-- M.suggested_keys and M.mode). Call it from init.lua, at load.
-- It does not raise when tuios is missing or old: Rex then has the fallback
-- actions, and tuios_check says why. A key for an action Rex does not have
-- is left unbound, and tuios_check names it.
function M.setup(o)
  opts = {}
  for k, v in pairs(defaults) do
    opts[k] = v
  end
  for k, v in pairs(o or {}) do
    opts[k] = v
  end
  loaded = {}
  local list, why = M.list()
  if rex.plugin ~= nil and list ~= nil and opts.blocks ~= false then
    rex.plugin{ name = "tuios", command = { M.program(), "rex-blocks" } }
  end
  if list == nil then
    loaded.note = why
  else
    loaded.signature = signature(list.actions)
    loaded.harnesses = list.harnesses
    for _, a in ipairs(list.actions) do
      if type(a) == "table" and a.name == "new_agent" then
        loaded.sheet = true
      end
    end
  end
  if list ~= nil and type(list.config_note) == "string" and list.config_note ~= "" then
    loaded.config_note = list.config_note
  end
  local known = {}
  local defined, clash = M.actions(list)
  if #clash > 0 then
    loaded.clash = "left out, since another action has the same Rex name: " .. table.concat(clash, ", ")
  end
  for _, a in ipairs(defined) do
    rex.action{
      name = a.name,
      title = a.title,
      description = a.description,
      category = "tuios",
      keywords = a.keywords,
      args = a.args,
      run = a.run,
    }
    known[a.name] = true
  end
  for _, a in ipairs(M.fleet_actions()) do
    rex.action{
      name = a.name, title = a.title, description = a.description, category = "tuios",
      keywords = a.keywords, args = a.args, run = a.run,
    }
    known[a.name] = true
    defined[#defined + 1] = a
  end
  if backend_opts() ~= nil then
    for _, a in ipairs(M.backend_actions()) do
      rex.action{
        name = a.name, title = a.title, description = a.description, category = "tuios",
        keywords = a.keywords, args = a.args, run = a.run,
      }
      known[a.name] = true
      defined[#defined + 1] = a
    end
    -- Rex runs pane-view --own again in each backend block after it restarts,
    -- with the command pane-view reports (resumeArgv in cmd/tuios). A rule
    -- trusts one command line exactly, so there is one for each form.
    if type(rex.match) ~= "table" then
      loaded.backend = "This Rex has no rex.match, so it does not resume backend blocks. Update Rex."
    else
      for name, command in pairs(M.resume_commands(M.program())) do
        local ok, err = pcall(rex.set, "resume.trust." .. name, { command = command })
        if not ok then
          loaded.backend = "Rex does not resume backend blocks: " .. tostring(err)
        end
      end
    end
  end
  loaded.count = #defined
  local unbound = {}
  local keys, mode_key = M.keys_of(opts.keys)
  -- keys = "prefix" puts tuios's whole prefix map in the mode. A suggested
  -- key on a letter the prefix map uses is left out. A key you name yourself
  -- is bound after the prefix map, so it wins.
  local prefix_binds = {}
  if opts.keys == "prefix" or (type(opts.keys) == "table" and opts.keys.prefix == true) then
    local rows, kwhy = M.keybinds()
    if rows == nil then
      loaded.prefix_note = kwhy
    else
      prefix_binds = M.prefix_keys(rows)
    end
    local taken, dropped = {}, {}
    for _, pk in ipairs(prefix_binds) do
      taken[M.mode .. "/" .. pk.key] = pk.action
    end
    for name, key in pairs(keys) do
      local own = type(opts.keys) == "table" and opts.keys[name] ~= nil
      if taken[key] ~= nil and not own then
        keys[name] = nil
        dropped[#dropped + 1] = name .. " (" .. key .. " runs " .. taken[key] .. ")"
      end
    end
    if #dropped > 0 then
      table.sort(dropped)
      loaded.key_clash = "suggested keys left out, since the tuios prefix map uses the key: " .. table.concat(dropped, ", ")
    end
  end
  local in_mode = #prefix_binds > 0
  for _, key in pairs(keys) do
    in_mode = in_mode or key:sub(1, #M.mode + 1) == M.mode .. "/"
  end
  if in_mode then
    -- Rex before key modes has no rex.mode; the keys still bind.
    pcall(rex.mode, M.mode, { exclusive = true })
  end
  if mode_key ~= nil then
    local ok, err = pcall(rex.bind, mode_key, "client.mode.enter", { name = M.mode, once = true })
    if not ok then
      unbound[#unbound + 1] = "mode (" .. tostring(err) .. ")"
    end
  end
  local prefix_bound, prefix_failed = 0, {}
  for _, pk in ipairs(prefix_binds) do
    local ok, err = pcall(rex.bind, M.mode .. "/" .. pk.key, "tuios_key", { action = pk.action })
    if ok then
      prefix_bound = prefix_bound + 1
    else
      prefix_failed[#prefix_failed + 1] = pk.action .. " on " .. pk.key .. " (" .. tostring(err) .. ")"
    end
  end
  if #prefix_binds > 0 then
    loaded.prefix_keys = prefix_bound
  end
  if #prefix_failed > 0 then
    table.sort(prefix_failed)
    loaded.prefix_note = "Rex did not bind these prefix keys: " .. table.concat(prefix_failed, ", ")
  end
  for name, key in pairs(keys) do
    local target = name
    if not known[target] and M.renamed[name] ~= nil then
      target = M.renamed[name]
    end
    if not known[target] then
      unbound[#unbound + 1] = tostring(name)
    else
      local ok, err = pcall(rex.bind, key, target)
      if not ok then
        unbound[#unbound + 1] = tostring(name) .. " (" .. tostring(err) .. ")"
      end
    end
  end
  local b = backend_opts()
  if b ~= nil and b.keys ~= false then
    for _, k in ipairs(M.backend_keys) do
      local ok, err = pcall(rex.bind, k[1], k[2], k[3])
      if not ok then
        unbound[#unbound + 1] = k[2] .. " on " .. k[1] .. " (" .. tostring(err) .. ")"
      end
    end
  end
  if #unbound > 0 then
    table.sort(unbound)
    loaded.keys = "not bound, since Rex has no such tuios action: " .. table.concat(unbound, ", ")
  end
  return M
end

return M
