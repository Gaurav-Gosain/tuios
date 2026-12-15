-- tsref.lua LIST: for each "lang<TAB>in<TAB>out" line, parse the file with
-- tree-sitter (with injections), paint each byte with the winning highlight
-- capture, and write runs "line start end capture" to out.
local list = _G.arg[1]
for entry in io.lines(list) do
  local lang, inp, out = entry:match("([^\t]+)\t([^\t]+)\t([^\t]+)")
  local f = io.open(inp, "rb")
  if not f then print("missing " .. tostring(inp)); goto continue end
  local src = f:read("*a"); f:close()
  local ok, parser = pcall(vim.treesitter.get_string_parser, src, lang)
  local o = io.open(out, "w")
  if not ok or not parser then
    o:write("ERROR no parser " .. lang .. "\n"); o:close()
  else
    parser:parse(true)
    local lines = vim.split(src, "\n", { plain = true })
    local paint = {}
    local depth = 0
    parser:for_each_tree(function(tree, ltree)
      local q = vim.treesitter.query.get(ltree:lang(), "highlights")
      if not q then return end
      local level = 0
      local p = ltree
      while p:parent() do level = level + 1; p = p:parent() end
      for id, node, md in q:iter_captures(tree:root(), src) do
        local name = q.captures[id]
        if name:sub(1, 1) ~= "_" and name ~= "spell" and name ~= "nospell" and name ~= "conceal" then
          local prio = tonumber(md.priority or (md[id] and md[id].priority)) or 100
          prio = prio + level * 1000
          local sr, sc, er, ec = node:range()
          for r = sr, er do
            local line = lines[r + 1] or ""
            local cs = (r == sr) and sc or 0
            local ce = (r == er) and ec or #line
            if ce > #line then ce = #line end
            local row = paint[r]
            if not row then row = {}; paint[r] = row end
            for c = cs, ce - 1 do
              local cur = row[c]
              if not cur or prio >= cur[2] then row[c] = { name, prio } end
            end
          end
        end
      end
    end)
    for r = 0, #lines - 1 do
      local row = paint[r]
      if row then
        local line = lines[r + 1]
        local c = 0
        while c < #line do
          local cur = row[c]
          if cur then
            local e = c + 1
            while e < #line and row[e] and row[e][1] == cur[1] do e = e + 1 end
            o:write(r, " ", c, " ", e, " ", cur[1], "\n")
            c = e
          else
            c = c + 1
          end
        end
      end
    end
    o:close()
  end
  ::continue::
end
