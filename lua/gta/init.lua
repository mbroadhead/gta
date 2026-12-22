-- gta for nvim: a key in buffers matching `pattern` opens the picker in a float and inserts the pick at the cursor.
-- The default pattern is Claude Code's Ctrl-G prompt file (an undocumented name; override it if it changes).
local M = {}

M.opts = { pattern = "claude-prompt-*.md", key = "<C-\\>", cmd = "gta" }

function M.pick()
  local win = vim.api.nvim_get_current_win()
  local row, col = unpack(vim.api.nvim_win_get_cursor(win))
  local was_insert = vim.api.nvim_get_mode().mode:sub(1, 1) == "i"
  local out = vim.fn.tempname()
  local buf = vim.api.nvim_create_buf(false, true)
  local w, h = math.floor(vim.o.columns * 0.9), math.floor(vim.o.lines * 0.8)
  local float = vim.api.nvim_open_win(buf, true, {
    relative = "editor", width = w, height = h, border = "rounded",
    row = math.floor((vim.o.lines - h) / 2), col = math.floor((vim.o.columns - w) / 2),
  })
  vim.fn.jobstart("GTA_INSERT=1 " .. M.opts.cmd .. " > " .. vim.fn.shellescape(out), { term = true, on_exit = function()
    vim.schedule(function()
      pcall(vim.api.nvim_win_close, float, true)
      pcall(vim.api.nvim_buf_delete, buf, { force = true })
      local o = vim.fn.filereadable(out) == 1 and vim.fn.readfile(out) or {}
      os.remove(out)
      local effect, text = o[1], o[2]
      if effect == "copy" then vim.notify("copied: " .. text) return end
      if effect ~= "insert" then return end
      text = text .. " "
      vim.api.nvim_set_current_win(win)
      vim.api.nvim_buf_set_text(0, row - 1, col, row - 1, col, { text })
      vim.api.nvim_win_set_cursor(win, { row, col + #text })
      if was_insert then
        vim.cmd(col + #text >= #vim.api.nvim_get_current_line() and "startinsert!" or "startinsert")
      end
    end)
  end })
  vim.cmd.startinsert()
end

function M.setup(opts)
  M.opts = vim.tbl_extend("force", M.opts, opts or {})
  vim.api.nvim_create_autocmd({ "BufRead", "BufNewFile" }, {
    group = vim.api.nvim_create_augroup("gta", {}),
    pattern = M.opts.pattern,
    callback = function(args)
      vim.keymap.set({ "n", "i" }, M.opts.key, M.pick, { buffer = args.buf, desc = "gta" })
    end,
  })
end

return M
