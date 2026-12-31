-- LuCI wvtun controller 1.4.0
module("luci.controller.wvtun", package.seeall)

local jsonc = require "luci.jsonc"

local GATEWAY_CONFIG = "/etc/wvtun/gateway.json"
local PENDING_CONFIG = "/etc/wvtun/pending.json"
local LOCK_FILE = "/etc/wvtun/.wvtun.lock"
local PAIR_CLAIM_TTL = 300
local DEFAULT_PORT = 18443
local PENDING_FRESH_WINDOW = 30
local PENDING_TTL = 600
local RESERVED_CIDRS = { "0.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "240.0.0.0/4" }

local function read_urandom_hex(byte_count)
	local f = io.open("/dev/urandom", "rb")
	if not f then return nil end
	local raw = f:read(byte_count)
	f:close()
	if not raw or #raw ~= byte_count then return nil end
	local out = {}
	for i = 1, #raw do
		out[i] = string.format("%02x", raw:byte(i))
	end
	return table.concat(out)
end

-- 与 wvtun-gateway 共享同一把 advisory flock，串行化 gateway.json / pending.json 修改。
-- 与 wvtun-gateway 共享同一把 advisory flock，串行化 gateway.json / pending.json 修改。
-- fail-closed：nixio 不可用或加锁失败时绝不无锁执行回调。
local function with_file_lock(fn)
	local ok_nixio, nixio = pcall(require, "nixio")
	if not ok_nixio or type(nixio) ~= "table" or type(nixio.open) ~= "function" then
		return false, "nixio_unavailable: 无法加载 nixio，已拒绝无锁写入"
	end
	local lock_fd, open_err = nixio.open(LOCK_FILE, "a", "600")
	if not lock_fd then
		return false, "lock_open_failed: " .. tostring(open_err)
	end
	local locked_ok, lock_err = pcall(function()
		if type(lock_fd.lock) ~= "function" then error("lock method unavailable") end
		lock_fd:lock("lock")
	end)
	if not locked_ok then
		pcall(function() lock_fd:close() end)
		return false, "lock_failed: " .. tostring(lock_err)
	end
	local ok, err = pcall(fn)
	pcall(function()
		if type(lock_fd.lock) == "function" then lock_fd:lock("ulock") end
		lock_fd:close()
	end)
	if not ok then return false, err end
	return true, nil
end

local function read_file(path)
	local f = io.open(path, "r")
	if not f then return nil end
	local s = f:read("*a")
	f:close()
	return s
end

local function read_json(path, default)
	local raw = read_file(path)
	if not raw or raw == "" then return default end
	local ok, value = pcall(jsonc.parse, raw)
	if not ok or type(value) ~= "table" then return default end
	return value
end

-- 写回前严格解析，避免文件损坏或读空时用 {} 覆盖原有配置与 clients。
local function read_json_strict(path)
	local raw = read_file(path)
	if not raw or raw == "" then return nil, "文件为空或不可读" end
	local ok, value = pcall(jsonc.parse, raw)
	if not ok or type(value) ~= "table" then return nil, "JSON 解析失败" end
	return value, raw
end

local temp_seq = 0
local function write_atomic(path, content)
	temp_seq = temp_seq + 1
	local suffix = read_urandom_hex(4) or (tostring(os.time()) .. "-" .. tostring(temp_seq))
	local tmp = path .. "." .. suffix .. ".tmp"
	local ok_nixio, nixio = pcall(require, "nixio")
	if ok_nixio and nixio and nixio.open then
		-- 直接以 0600 权限创建临时文件，避免 io.open 受 umask 影响产生短暂 0644 窗口。
		local fd, err = nixio.open(tmp, "w", "600")
		if not fd then return false, err end
		local wrote, werr = fd:write(content)
		fd:close()
		if not wrote then
			os.remove(tmp)
			return false, werr
		end
	else
		local f, err = io.open(tmp, "w")
		if not f then return false, err end
		local ok, werr = f:write(content)
		f:close()
		if not ok then
			os.remove(tmp)
			return false, werr
		end
		pcall(function()
			local fs = require "nixio.fs"
			fs.chmod(tmp, "600")
		end)
	end
	local renamed, rerr = os.rename(tmp, path)
	if not renamed then
		os.remove(tmp)
		return false, rerr
	end
	return true
end

local function write_json(path, value)
	local encoded = jsonc.stringify(value)
	if not encoded then return false, "JSON 编码失败" end
	return write_atomic(path, encoded)
end

-- 空 Lua 表在 luci.jsonc 中会被序列化为 {}，这里确保空列表始终输出 []。
local function write_array_json(path, list)
	if type(list) ~= "table" or #list == 0 then
		return write_atomic(path, "[]")
	end
	return write_json(path, list)
end

-- luci.jsonc 无法区分空数组和空对象；clients 为空时必须显式输出 []，
-- 避免 Go 端将 {} 解析为 []ClientEntry 失败。
local function write_gateway_json(path, gw)
	local has_clients = type(gw.clients) == "table" and #gw.clients > 0
	if has_clients then
		return write_json(path, gw)
	end
	local copy = {}
	for k, v in pairs(gw) do
		if k ~= "clients" then copy[k] = v end
	end
	local encoded = jsonc.stringify(copy)
	if not encoded then return false, "JSON 编码失败" end
	encoded = encoded:gsub("^%s+", ""):gsub("%s+$", "")
	if encoded == "{}" then
		encoded = "{\"clients\":[]}"
	elseif encoded:sub(-1) == "}" then
		encoded = encoded:sub(1, -2) .. ",\"clients\":[]}"
	else
		return false, "JSON 编码失败"
	end
	return write_atomic(path, encoded)
end

local function json_response(status, payload)
	luci.http.status(status, status == 200 and "OK" or "Error")
	luci.http.header("Cache-Control", "no-store, no-cache, must-revalidate")
	luci.http.prepare_content("application/json")
	luci.http.write_json(payload)
end

-- luci.jsonc 无法区分空数组和空对象，策略里的 dns 为空时必须输出 []。
-- 这里只拼接已经过严格校验的字段（IPv4/CIDR 字符串与整数），字符串部分仍由 jsonc 转义。
local function json_string_array(list)
	local parts = {}
	for _, value in ipairs(list or {}) do
		if type(value) == "string" then
			parts[#parts + 1] = jsonc.stringify(value) or '""'
		end
	end
	return "[" .. table.concat(parts, ",") .. "]"
end

local function json_integer_or_null(value)
	local number = tonumber(value)
	if not number then return "null" end
	return string.format("%d", math.floor(number))
end

local function policy_json(policy)
	return "{"
		.. "\"version\":" .. json_integer_or_null(policy.version) .. ","
		.. "\"routes\":" .. json_string_array(policy.routes) .. ","
		.. "\"dns\":" .. json_string_array(policy.dns) .. ","
		.. "\"mtu\":" .. json_integer_or_null(policy.mtu)
		.. "}"
end

local function policy_for_output(raw)
	if type(raw) ~= "table" then return nil end
	local routes, dns = {}, {}
	if type(raw.routes) == "table" then
		for _, route in ipairs(raw.routes) do
			if type(route) == "string" then routes[#routes + 1] = route end
		end
	end
	if type(raw.dns) == "table" then
		for _, server in ipairs(raw.dns) do
			if type(server) == "string" then dns[#dns + 1] = server end
		end
	end
	return {
		version = tonumber(raw.version),
		routes = routes,
		dns = dns,
		mtu = tonumber(raw.mtu),
	}
end

local function trim(value)
	if type(value) ~= "string" then return "" end
	return (value:gsub("^%s+", ""):gsub("%s+$", ""))
end

local function split_lines(raw)
	local lines = {}
	if type(raw) ~= "string" then return lines end
	raw = raw:gsub("\r\n", "\n"):gsub("\r", "\n")
	for line in (raw .. "\n"):gmatch("(.-)\n") do
		local value = trim(line)
		if value ~= "" then lines[#lines + 1] = value end
	end
	return lines
end

local function parse_ipv4(value)
	if type(value) ~= "string" then return nil end
	local a, b, c, d = value:match("^(%d+)%.(%d+)%.(%d+)%.(%d+)$")
	if not a then return nil end
	local parts = { a, b, c, d }
	local numbers = {}
	for i = 1, 4 do
		local part = parts[i]
		if #part > 3 then return nil end
		-- 拒绝前导零，避免与 Go 的 net.ParseIP 解析结果不一致。
		if #part > 1 and part:sub(1, 1) == "0" then return nil end
		local number = tonumber(part)
		if not number or number < 0 or number > 255 then return nil end
		numbers[i] = number
	end
	return numbers
end

local function ipv4_to_number(numbers)
	return ((numbers[1] * 256 + numbers[2]) * 256 + numbers[3]) * 256 + numbers[4]
end

local function number_to_ipv4(number)
	local a = math.floor(number / 16777216) % 256
	local b = math.floor(number / 65536) % 256
	local c = math.floor(number / 256) % 256
	local d = number % 256
	return string.format("%d.%d.%d.%d", a, b, c, d)
end

-- 返回规范化后的 IPv4 CIDR 与前缀长度；不合法返回 nil。
local function parse_cidr(value)
	if type(value) ~= "string" then return nil end
	local address, prefix = value:match("^([^/]+)/(%d+)$")
	if not address or not prefix then return nil end
	if #prefix > 2 then return nil end
	if #prefix > 1 and prefix:sub(1, 1) == "0" then return nil end
	local numbers = parse_ipv4(address)
	if not numbers then return nil end
	local bits = tonumber(prefix)
	if not bits or bits < 0 or bits > 32 then return nil end
	if bits == 0 then return "0.0.0.0/0", 0 end
	local block = 2 ^ (32 - bits)
	local network = ipv4_to_number(numbers)
	network = network - (network % block)
	return number_to_ipv4(network) .. "/" .. tostring(bits), bits
end


-- RFC3339 时间解析为 Unix 秒（兼容 UTC/Z、时区偏移与小数秒）。
-- Lua pattern 不支持 `|` 交替，因此时区必须单独解析。
local function parse_time_to_epoch(value)
	if type(value) == "number" and value == value then
		if value > 1000000000000 then return math.floor(value / 1000) end
		return math.floor(value)
	end
	if type(value) ~= "string" or value == "" then return nil end
	if value:match("^%d+$") then
		local n = tonumber(value)
		if n and n > 1000000000000 then return math.floor(n / 1000) end
		if n then return math.floor(n) end
	end
	-- Go 的 RFC3339Nano 可能带 0-9 位小数秒；先剥离小数部分再匹配。
	value = value:gsub("(%:%d%d)%.%d+", "%1", 1)
	local y, mo, d, h, mi, s, tz = value:match("^(%d%d%d%d)-(%d%d)-(%d%d)T(%d%d):(%d%d):(%d%d)(.*)$")
	if not y or #tz == 0 then return nil end
	local yy = tonumber(y)
	local mm = tonumber(mo)
	local dd = tonumber(d)
	if mm <= 2 then yy = yy - 1 end
	local era = math.floor((yy >= 0 and yy or yy - 399) / 400)
	local yoe = yy - era * 400
	local doy = math.floor((153 * ((mm > 2) and (mm - 3) or (mm + 9)) + 2) / 5) + dd - 1
	local doe = yoe * 365 + math.floor(yoe / 4) - math.floor(yoe / 100) + doy
	local days = era * 146097 + doe - 719468
	local sec = days * 86400 + tonumber(h) * 3600 + tonumber(mi) * 60 + tonumber(s)
	if tz ~= "Z" and tz ~= "z" then
		local sign, oh, om = tz:match("^([+-])(%d%d):(%d%d)$")
		if not sign then return nil end
		local offset = tonumber(oh) * 3600 + tonumber(om) * 60
		if sign == "-" then offset = -offset end
		sec = sec - offset
	end
	return sec
end

local function cidr_range(cidr)
	local normalized, bits = parse_cidr(cidr)
	if not normalized then return nil end
	local addr = normalized:match("^([^/]+)/")
	local nums = parse_ipv4(addr)
	if not nums then return nil end
	local ipnum = ipv4_to_number(nums)
	local size = 2 ^ (32 - bits)
	local network = ipnum - (ipnum % size)
	return network, network + size - 1, bits
end

local function cidrs_overlap(a, b)
	local a0, a1 = cidr_range(a)
	local b0, b1 = cidr_range(b)
	if not a0 or not b0 then return false end
	return not (a1 < b0 or b1 < a0)
end

local function ip_in_cidr(ip_str, cidr)
	local ipnums = parse_ipv4(ip_str)
	if not ipnums then return false end
	local ipnum = ipv4_to_number(ipnums)
	local net0, net1 = cidr_range(cidr)
	if not net0 then return false end
	return ipnum >= net0 and ipnum <= net1
end

local function pair_hint_from_hash(hash)
	if type(hash) ~= "string" or #hash ~= 64 or not hash:match("^[0-9a-fA-F]+$") then return "" end
	return hash:sub(1, 8):lower()
end

-- 校验并规范化表单提交的策略；失败时返回 nil 与中文原因。
local function build_policy(routes_raw, dns_raw, mtu_raw)
	if type(routes_raw) ~= "string" or #routes_raw > 16384 then
		return nil, "路由列表为空或过长"
	end
	if type(dns_raw) ~= "string" or #dns_raw > 16384 then
		return nil, "DNS 列表过长"
	end

	local route_lines = split_lines(routes_raw)
	if #route_lines == 0 then
		return nil, "至少需要填写一条路由网段"
	end
	if #route_lines > 256 then
		return nil, "路由网段数量过多（最多 256 条）"
	end

	local routes, seen_routes = {}, {}
	for index, line in ipairs(route_lines) do
		if #line > 18 then
			return nil, "第 " .. tostring(index) .. " 条路由不是有效的 IPv4 CIDR"
		end
		local normalized, bits = parse_cidr(line)
		if not normalized then
			return nil, "第 " .. tostring(index) .. " 条路由不是有效的 IPv4 CIDR（应形如 10.0.1.0/24）"
		end
		if bits == 0 or normalized == "0.0.0.0/0" then
			return nil, "路由不允许使用 0.0.0.0/0，否则所有流量都会进入隧道并可能造成连接回环"
		end
		if seen_routes[normalized] then
			return nil, "路由网段重复：" .. normalized
		end
		for _, reserved in ipairs(RESERVED_CIDRS) do
			if cidrs_overlap(normalized, reserved) then
				return nil, "路由网段与保留网段重叠：" .. normalized .. "（保留：" .. reserved .. "）"
			end
		end
		seen_routes[normalized] = true
		routes[#routes + 1] = normalized
	end

	local dns_lines = split_lines(dns_raw)
	if #dns_lines > 64 then
		return nil, "DNS 服务器数量过多（最多 64 个）"
	end
	local dns, seen_dns = {}, {}
	for index, line in ipairs(dns_lines) do
		local numbers = parse_ipv4(line)
		if not numbers then
			return nil, "第 " .. tostring(index) .. " 个 DNS 不是有效的 IPv4 地址"
		end
		if numbers[1] == 0 and numbers[2] == 0 and numbers[3] == 0 and numbers[4] == 0 then
			return nil, "第 " .. tostring(index) .. " 个 DNS 不能为 0.0.0.0"
		end
		if numbers[1] >= 224 and numbers[1] <= 239 then
			return nil, "第 " .. tostring(index) .. " 个 DNS 不能为组播地址"
		end
		local normalized = number_to_ipv4(ipv4_to_number(numbers))
		local in_route = false
		for _, route in ipairs(routes) do
			if ip_in_cidr(normalized, route) then in_route = true break end
		end
		if not in_route then
			return nil, "第 " .. tostring(index) .. " 个 DNS 不属于任何已填写的路由网段"
		end
		if not seen_dns[normalized] then
			seen_dns[normalized] = true
			dns[#dns + 1] = normalized
		end
	end

	local mtu_text = trim(mtu_raw)
	if not mtu_text:match("^%d+$") or #mtu_text > 5 then
		return nil, "MTU 必须是 576 到 9000 之间的整数"
	end
	local mtu = tonumber(mtu_text)
	if not mtu or mtu < 576 or mtu > 9000 then
		return nil, "MTU 必须是 576 到 9000 之间的整数"
	end

	local policy = { routes = routes, mtu = math.floor(mtu) }
	if #dns > 0 then policy.dns = dns end
	return policy
end

local function policy_fingerprint(policy)
	if type(policy) ~= "table" then return nil end
	local routes, dns = {}, {}
	if type(policy.routes) == "table" then
		for _, route in ipairs(policy.routes) do
			if type(route) == "string" then routes[#routes + 1] = route end
		end
	end
	if type(policy.dns) == "table" then
		for _, server in ipairs(policy.dns) do
			if type(server) == "string" then dns[#dns + 1] = server end
		end
	end
	local mtu = tonumber(policy.mtu)
	return table.concat(routes, ",")
		.. "|" .. table.concat(dns, ",")
		.. "|" .. (mtu and string.format("%d", math.floor(mtu)) or "")
end

local function action_error(status, code_value, message)
	json_response(status, { ok = false, error = code_value, message = message })
end

local function request_id()
	local id = luci.http.formvalue("id")
	if type(id) == "string" then
		id = id:match("^%s*(.-)%s*$")
	end
	if type(id) ~= "string" or id == "" or #id > 64 or not id:match("^[A-Za-z0-9_.-]+$") then
		return nil
	end
	return id
end

local function require_action_request()
	if luci.http.getenv("REQUEST_METHOD") ~= "POST" then
		action_error(405, "method_not_allowed", "请使用 POST 请求")
		return false
	end
	local token = luci.http.formvalue("token")
	if not token or token ~= luci.dispatcher.context.authtoken then
		action_error(403, "invalid_token", "页面凭据已失效，请刷新页面后重试")
		return false
	end
	return true
end

local function gateway_running()
	return luci.sys.call("pidof wvtun-gateway >/dev/null 2>&1") == 0
end

local function sleep_seconds(seconds)
	pcall(function()
		luci.sys.call("sleep " .. tostring(seconds))
	end)
end

-- 重启网关并确认进程稳定存活；启动脚本返回非 0 时也再检查一次进程状态。
local function restart_gateway()
	local code = luci.sys.call("/etc/init.d/wvtun restart >/dev/null 2>&1")
	for _ = 1, 4 do
		if gateway_running() then
			sleep_seconds(1)
			if gateway_running() then return true end
		else
			sleep_seconds(1)
		end
	end
	return code == 0 and gateway_running()
end

local function gateway_port(gw)
	local listen = type(gw.listen) == "string" and gw.listen or ""
	local port = listen:match(":(%d+)$")
	return tonumber(port) or DEFAULT_PORT
end

local function wan_host()
	local out = luci.sys.exec("ubus call network.interface.wan status 2>/dev/null")
	local status = out and jsonc.parse(out)
	local addrs = type(status) == "table" and status["ipv4-address"] or nil
	if type(addrs) == "table" then
		for _, addr in ipairs(addrs) do
			if type(addr) == "table" and type(addr.address) == "string" and addr.address ~= "" then
				return addr.address
			end
		end
	end
	-- 静态地址配置的兜底读取
	local ip = luci.sys.exec("uci -q get network.wan.ipaddr 2>/dev/null")
	ip = type(ip) == "string" and ip:gsub("%s+", "") or ""
	return ip
end

local function next_ip(clients, gw)
	local used = {}
	for _, client in ipairs(clients) do
		if type(client) == "table" and type(client.ip) == "string" then
			used[client.ip] = true
		end
	end
	local tun_addr = type(gw) == "table" and type(gw.tun_addr) == "string" and gw.tun_addr or "10.200.0.1/24"
	local addr_part, prefix_part = tun_addr:match("^([^/]+)/(%d+)$")
	local numbers = addr_part and parse_ipv4(addr_part) or parse_ipv4("10.200.0.1")
	if not numbers then return nil end
	local bits = tonumber(prefix_part) or 24
	if bits < 1 or bits > 32 then return nil end
	local gw_num = ipv4_to_number(numbers)
	used[number_to_ipv4(gw_num)] = true
	local size = 2 ^ (32 - bits)
	local network = gw_num - (gw_num % size)
	local broadcast = network + size - 1
	local first, last
	if bits >= 31 then
		first = network
		last = broadcast
	else
		first = network + 1
		last = broadcast - 1
	end
	for addr = first, last do
		local ip = number_to_ipv4(addr)
		if not used[ip] then return ip end
	end
	return nil
end

local function vip_valid_in_subnet(ip_str, tun_addr)
	local ipnums = parse_ipv4(ip_str)
	if not ipnums then return false end
	local ipnum = ipv4_to_number(ipnums)
	local addr_part, prefix_part = (type(tun_addr)=="string" and tun_addr or ""):match("^([^/]+)/(%d+)$")
	local nums = addr_part and parse_ipv4(addr_part) or nil
	if not nums then return false end
	local bits = tonumber(prefix_part)
	if not bits or bits < 1 or bits > 32 then return false end
	local gw_num = ipv4_to_number(nums)
	local size = 2 ^ (32 - bits)
	local network = gw_num - (gw_num % size)
	local broadcast = network + size - 1
	if ipnum < network or ipnum > broadcast then return false end
	if bits < 31 then
		if ipnum == network or ipnum == broadcast then return false end
	end
	return true
end

local function client_exists(clients, id)
	for _, client in ipairs(clients) do
		if type(client) == "table" and client.id == id then return true end
	end
	return false
end

local function client_index(clients, id)
	for i, client in ipairs(clients) do
		if type(client) == "table" and client.id == id then return i end
	end
	return nil
end

local function pending_index(pending, id)
	for i, entry in ipairs(pending) do
		if type(entry) == "table" and entry.id == id then return i end
	end
	return nil
end

local function generate_token()
	local token = read_urandom_hex(32)
	if token and #token == 64 then return token end
	local out = luci.sys.exec("openssl rand -hex 32 2>/dev/null")
	out = type(out) == "string" and out:gsub("%s+", "") or ""
	if #out == 64 and out:match("^[0-9a-fA-F]+$") then
		return out:lower()
	end
	-- 严禁退回基于时间戳的弱令牌。
	return nil
end

function index()
	entry({"admin", "services", "wvtun"}, call("page"), _("WebVPN 组网"), 60)
	entry({"admin", "services", "wvtun", "data"}, call("data"), nil).leaf = true
	entry({"admin", "services", "wvtun", "approve"}, call("approve"), nil).leaf = true
	entry({"admin", "services", "wvtun", "reapprove"}, call("reapprove"), nil).leaf = true
	entry({"admin", "services", "wvtun", "reject"}, call("reject"), nil).leaf = true
	entry({"admin", "services", "wvtun", "remove"}, call("remove"), nil).leaf = true
	entry({"admin", "services", "wvtun", "reveal"}, call("reveal"), nil).leaf = true
	entry({"admin", "services", "wvtun", "policy"}, call("policy"), nil).leaf = true
end

function page()
	luci.template.render("wvtun/overview", { wvtun_token = luci.dispatcher.context.authtoken })
end

function data()
	local gw = read_json(GATEWAY_CONFIG, {})
	local pending = read_json(PENDING_CONFIG, {})
	if type(gw.clients) ~= "table" then gw.clients = {} end
	if type(pending) ~= "table" then pending = {} end
	local policy = policy_for_output(gw.policy)
	local gateway = {
		running = gateway_running(),
		wan_host = wan_host(),
		port = gateway_port(gw),
		tun_addr = type(gw.tun_addr) == "string" and gw.tun_addr or "",
	}

	local now = os.time()
	-- 不在 /data 轮询响应中批量下发明文令牌；查看/复制改为按需调用 POST /reveal。
	local public_clients = {}
	for _, client in ipairs(gw.clients) do
		if type(client) == "table" then
			local claim_hash = type(client.pair_claim_hash) == "string" and client.pair_claim_hash or ""
			local claim_expires = parse_time_to_epoch(client.pair_claim_expires)
			local claim_status = "none"
			if claim_hash ~= "" and #claim_hash == 64 then
				if claim_expires and claim_expires > now then
					claim_status = "active"
				else
					claim_status = "expired"
				end
			end
			table.insert(public_clients, {
				id = type(client.id) == "string" and client.id or "",
				ip = type(client.ip) == "string" and client.ip or "",
				has_token = type(client.token) == "string" and client.token ~= "",
				pair_claim_status = claim_status,
				pair_claim_hint = pair_hint_from_hash(claim_hash),
				pair_claim_expires = claim_expires,
			})
		end
	end
	local public_pending = {}
	for _, entry in ipairs(pending) do
		if type(entry) == "table" then
			local pair_hash = type(entry.pair_hash) == "string" and entry.pair_hash or ""
			local last_epoch = parse_time_to_epoch(entry.last_seen)
			local stale = false
			local expired = false
			if last_epoch then
				local age = now - last_epoch
				if age > PENDING_FRESH_WINDOW then stale = true end
				if age > PENDING_TTL then expired = true end
			end
			table.insert(public_pending, {
				id = type(entry.id) == "string" and entry.id or "",
				remote_addr = type(entry.remote_addr) == "string" and entry.remote_addr or "",
				first_seen = entry.first_seen,
				last_seen = entry.last_seen,
				count = tonumber(entry.count) or 1,
				pair_hint = pair_hint_from_hash(pair_hash),
				stale = stale,
				expired = expired,
			})
		end
	end
	-- 手工拼接顶层对象只为让 policy 在未配置时固定输出 null（jsonc 会省略 nil 字段），
	-- 且空 clients/pending 始终输出 JSON 数组 []。
	local clients_json = #public_clients == 0 and "[]" or (jsonc.stringify(public_clients) or "[]")
	local pending_json = #public_pending == 0 and "[]" or (jsonc.stringify(public_pending) or "[]")
	local gateway_json = jsonc.stringify(gateway) or "{}"
	luci.http.header("Cache-Control", "no-store, no-cache, must-revalidate")
	luci.http.prepare_content("application/json")
	luci.http.write("{"
		.. "\"clients\":" .. clients_json .. ","
		.. "\"pending\":" .. pending_json .. ","
		.. "\"gateway\":" .. gateway_json .. ","
		.. "\"policy\":" .. (policy and policy_json(policy) or "null") .. ","
		.. "\"generated_at\":" .. tostring(os.time())
		.. "}")
end

function reveal()
	if not require_action_request() then return end
	local id = request_id()
	if not id then
		action_error(400, "invalid_id", "设备 ID 无效")
		return
	end
	local gw = read_json(GATEWAY_CONFIG, {})
	if type(gw.clients) ~= "table" then gw.clients = {} end
	local idx = client_index(gw.clients, id)
	if not idx then
		action_error(404, "not_found", "该设备已不在已配对列表中")
		return
	end
	local token = gw.clients[idx].token
	if type(token) ~= "string" or token == "" then
		action_error(404, "no_token", "该设备没有可用令牌")
		return
	end
	json_response(200, { ok = true, id = id, token = token })
end

function approve()
	if not require_action_request() then return end
	local id = request_id()
	if not id then
		action_error(400, "invalid_id", "设备 ID 无效")
		return
	end
	local submitted_hint = trim(luci.http.formvalue("pair_hint") or "")
	if submitted_hint == "" then
		action_error(400, "missing_pair_hint", "缺少 8 位核对码，请在页面中输入设备显示的核对码后再批准")
		return
	end
	submitted_hint = submitted_hint:lower()

	local result_status, result_payload
	local lock_ok, lock_err = with_file_lock(function()
		local gw, old_gateway_raw = read_json_strict(GATEWAY_CONFIG)
		if not gw then
			result_status = 500
			result_payload = { ok = false, error = "config_corrupt", message = "读取网关配置失败（" .. tostring(old_gateway_raw) .. "），已中止写入以防覆盖原有设备" }
			return
		end
		local old_pending_raw = read_file(PENDING_CONFIG)
		local pending = read_json(PENDING_CONFIG, {})
		if type(gw.clients) ~= "table" then gw.clients = {} end
		if type(pending) ~= "table" then pending = {} end

		local idx = pending_index(pending, id)
		if not idx then
			result_status = 404
			result_payload = { ok = false, error = "not_pending", message = "该设备已不在待审批列表中，可能已被处理" }
			return
		end
		if client_exists(gw.clients, id) then
			result_status = 409
			result_payload = { ok = false, error = "already_paired", message = "该设备 ID 已被配对，请先检查现有客户端配置" }
			return
		end

		local entry = pending[idx]
		local pair_hash = type(entry.pair_hash) == "string" and entry.pair_hash or ""
		if #pair_hash ~= 64 or not pair_hash:match("^[0-9a-fA-F]+$") then
			result_status = 409
			result_payload = { ok = false, error = "invalid_pair_hash", message = "待审批设备缺少合法配对哈希（pair_hash），已拒绝批准（N4）" }
			return
		end
		pair_hash = pair_hash:lower()
		local expected_hint = pair_hash:sub(1, 8)
		if submitted_hint ~= expected_hint then
			result_status = 400
			result_payload = { ok = false, error = "pair_hint_mismatch", message = "核对码不匹配，请核对设备显示的 8 位核对码后重试" }
			return
		end
		local now = os.time()
		local last_epoch = parse_time_to_epoch(entry.last_seen)
		if not last_epoch or (now - last_epoch) > PENDING_FRESH_WINDOW then
			result_status = 409
			result_payload = { ok = false, error = "pending_stale", message = "待审批请求已超过新鲜度窗口（30 秒），请等待客户端重新发起配对后再批准" }
			return
		end

		local ip = next_ip(gw.clients, gw)
		if not ip then
			result_status = 409
			result_payload = { ok = false, error = "pool_exhausted", message = "虚拟地址池已用尽" }
			return
		end
		if not vip_valid_in_subnet(ip, type(gw.tun_addr)=="string" and gw.tun_addr or "") then
			result_status = 409
			result_payload = { ok = false, error = "invalid_vip", message = "分配的虚拟地址不属于隧道子网或为网络/广播地址" }
			return
		end

		local token = generate_token()
		if not token then
			result_status = 500
			result_payload = { ok = false, error = "token_failed", message = "无法生成安全的随机访问令牌" }
			return
		end

		local client = { id = id, token = token, ip = ip, pair_claim_hash = pair_hash, pair_claim_expires = now + PAIR_CLAIM_TTL }
		table.insert(gw.clients, client)

		local new_pending = {}
		for i, item in ipairs(pending) do
			if i ~= idx then table.insert(new_pending, item) end
		end

		local ok, err = write_gateway_json(GATEWAY_CONFIG, gw)
		if not ok then
			result_status = 500
			result_payload = { ok = false, error = "write_failed", message = "写入网关配置失败：" .. tostring(err) }
			return
		end
		ok, err = write_array_json(PENDING_CONFIG, new_pending)
		if not ok then
			if old_gateway_raw then write_atomic(GATEWAY_CONFIG, old_gateway_raw) end
			result_status = 500
			result_payload = { ok = false, error = "write_failed", message = "写入待审批列表失败：" .. tostring(err) }
			return
		end

		if not restart_gateway() then
			if old_gateway_raw then write_atomic(GATEWAY_CONFIG, old_gateway_raw) end
			if old_pending_raw then write_atomic(PENDING_CONFIG, old_pending_raw) end
			restart_gateway()
			result_status = 500
			result_payload = { ok = false, error = "restart_failed", message = "网关服务重启失败，已恢复批准前的配置，请检查 wvtun 服务" }
			return
		end

		result_status = 200
		result_payload = {
			ok = true,
			id = id,
			ip = ip,
			token = token,
			has_pair_claim = true,
			restarted = true,
		}
	end)
	if not lock_ok then
		json_response(500, { ok = false, error = "lock_failed", message = "获取文件锁失败，已拒绝无锁写入：" .. tostring(lock_err) })
		return
	end
	json_response(result_status or 500, result_payload or { ok = false, error = "internal_error", message = "操作失败" })
end

function reapprove()
	if not require_action_request() then return end
	local id = request_id()
	if not id then
		action_error(400, "invalid_id", "设备 ID 无效")
		return
	end

	local result_status, result_payload
	local lock_ok, lock_err = with_file_lock(function()
		local gw, old_raw = read_json_strict(GATEWAY_CONFIG)
		if not gw then
			result_status = 500
			result_payload = { ok = false, error = "config_corrupt", message = "读取网关配置失败（" .. tostring(old_raw) .. "），已中止写入以防覆盖原有设备" }
			return
		end
		if type(gw.clients) ~= "table" then gw.clients = {} end

		local idx = client_index(gw.clients, id)
		if not idx then
			result_status = 404
			result_payload = { ok = false, error = "not_found", message = "该设备已不在已配对列表中" }
			return
		end
		local client = gw.clients[idx]
		local claim_hash = type(client.pair_claim_hash) == "string" and client.pair_claim_hash or ""
		if #claim_hash ~= 64 or not claim_hash:match("^[0-9a-fA-F]+$") then
			result_status = 409
			result_payload = { ok = false, error = "invalid_pair_claim", message = "该设备没有合法的配对哈希，无法重新批准（请删除后重新配对）" }
			return
		end
		claim_hash = claim_hash:lower()
		local expires = parse_time_to_epoch(client.pair_claim_expires) or 0
		local now = os.time()
		if expires > now then
			result_status = 409
			result_payload = { ok = false, error = "claim_not_expired", message = "该设备的配对凭据尚未过期，无需重新批准" }
			return
		end

		client.pair_claim_hash = claim_hash
		client.pair_claim_expires = now + PAIR_CLAIM_TTL
		gw.clients[idx] = client

		local ok, err = write_gateway_json(GATEWAY_CONFIG, gw)
		if not ok then
			result_status = 500
			result_payload = { ok = false, error = "write_failed", message = "写入网关配置失败：" .. tostring(err) }
			return
		end
		if not restart_gateway() then
			if old_raw then write_atomic(GATEWAY_CONFIG, old_raw) end
			restart_gateway()
			result_status = 500
			result_payload = { ok = false, error = "restart_failed", message = "网关服务重启失败，已恢复重新批准前的配置" }
			return
		end
		result_status = 200
		result_payload = { ok = true, id = id, reapproved = true, restarted = true }
	end)
	if not lock_ok then
		json_response(500, { ok = false, error = "lock_failed", message = "获取文件锁失败，已拒绝无锁写入：" .. tostring(lock_err) })
		return
	end
	json_response(result_status or 500, result_payload or { ok = false, error = "internal_error", message = "操作失败" })
end

function reject()
	if not require_action_request() then return end
	local id = request_id()
	if not id then
		action_error(400, "invalid_id", "设备 ID 无效")
		return
	end

	local result_status, result_payload
	local lock_ok, lock_err = with_file_lock(function()
		local pending = read_json(PENDING_CONFIG, {})
		if type(pending) ~= "table" then pending = {} end
		local idx = pending_index(pending, id)
		if not idx then
			result_status = 404
			result_payload = { ok = false, error = "not_pending", message = "该设备已不在待审批列表中，可能已被处理" }
			return
		end
		local new_pending = {}
		for i, entry in ipairs(pending) do
			if i ~= idx then table.insert(new_pending, entry) end
		end
		local ok, err = write_array_json(PENDING_CONFIG, new_pending)
		if not ok then
			result_status = 500
			result_payload = { ok = false, error = "write_failed", message = "写入待审批列表失败：" .. tostring(err) }
			return
		end
		result_status = 200
		result_payload = { ok = true, id = id, removed = true }
	end)
	if not lock_ok then
		json_response(500, { ok = false, error = "lock_failed", message = "获取文件锁失败，已拒绝无锁写入：" .. tostring(lock_err) })
		return
	end
	json_response(result_status or 500, result_payload or { ok = false, error = "internal_error", message = "操作失败" })
end

function remove()
	if not require_action_request() then return end
	local id = request_id()
	if not id then
		action_error(400, "invalid_id", "设备 ID 无效")
		return
	end

	local result_status, result_payload
	local lock_ok, lock_err = with_file_lock(function()
		local gw, old_raw = read_json_strict(GATEWAY_CONFIG)
		if not gw then
			result_status = 500
			result_payload = { ok = false, error = "config_corrupt", message = "读取网关配置失败（" .. tostring(old_raw) .. "），已中止删除以防覆盖原有配置" }
			return
		end
		if type(gw.clients) ~= "table" then gw.clients = {} end

		local idx = client_index(gw.clients, id)
		if not idx then
			result_status = 404
			result_payload = { ok = false, error = "not_found", message = "该设备已不在已配对列表中，可能已被删除" }
			return
		end

		local removed = gw.clients[idx]
		local removed_ip = type(removed.ip) == "string" and removed.ip or ""
		local new_clients = {}
		for i, client in ipairs(gw.clients) do
			if i ~= idx then table.insert(new_clients, client) end
		end
		gw.clients = new_clients

		local ok, err = write_gateway_json(GATEWAY_CONFIG, gw)
		if not ok then
			result_status = 500
			result_payload = { ok = false, error = "write_failed", message = "写入网关配置失败：" .. tostring(err) }
			return
		end

		-- 重启网关以断开该设备的现有会话并使其访问令牌立即失效。
		if not restart_gateway() then
			local restored
			if old_raw then
				restored = write_atomic(GATEWAY_CONFIG, old_raw)
			else
				table.insert(new_clients, idx, removed)
				gw.clients = new_clients
				restored = write_gateway_json(GATEWAY_CONFIG, gw)
			end
			local rollback_running = restart_gateway()
			local zero_hint = #new_clients == 0 and "（旧版网关要求至少保留一台已配对设备，如需清空请升级网关）" or ""
			result_status = 500
			if restored and rollback_running then
				result_payload = { ok = false, error = "restart_failed", message = "网关服务重启失败" .. zero_hint .. "，已恢复为删除前的配置并重新启动服务" }
			elseif restored then
				result_payload = { ok = false, error = "restart_failed", message = "网关服务重启失败" .. zero_hint .. "，已恢复为删除前的配置，但服务仍未运行。请在 OpenWrt 上检查 wvtun 服务" }
			else
				result_payload = { ok = false, error = "restart_failed", message = "网关服务重启失败" .. zero_hint .. "，且配置恢复失败，请立即登录 OpenWrt 检查 /etc/wvtun/gateway.json 与 wvtun 服务" }
			end
			return
		end

		result_status = 200
		result_payload = {
			ok = true,
			id = id,
			ip = removed_ip,
			removed = true,
			restarted = true,
		}
	end)
	if not lock_ok then
		json_response(500, { ok = false, error = "lock_failed", message = "获取文件锁失败，已拒绝无锁写入：" .. tostring(lock_err) })
		return
	end
	json_response(result_status or 500, result_payload or { ok = false, error = "internal_error", message = "操作失败" })
end

function policy()
	if not require_action_request() then return end

	local new_policy, validation_error = build_policy(
		luci.http.formvalue("routes"),
		luci.http.formvalue("dns") or "",
		luci.http.formvalue("mtu")
	)
	if not new_policy then
		action_error(400, "invalid_policy", validation_error or "策略格式无效")
		return
	end

	local err_status, err_code, err_msg
	local saved_policy = nil
	local lock_ok, lock_err = with_file_lock(function()
		-- 保留 gateway.json 中除 policy 外的所有字段（listen/tun/clients/pending_file 等）。
		local gw, old_raw = read_json_strict(GATEWAY_CONFIG)
		if not gw then
			err_status, err_code, err_msg = 500, "config_corrupt", "读取网关配置失败（" .. tostring(old_raw) .. "），已中止保存以防覆盖原有设备"
			return
		end
		local old_policy = gw.policy
		local old_version = 0
		if type(old_policy) == "table" then
			local parsed = tonumber(old_policy.version)
			if parsed and parsed >= 0 then old_version = math.floor(parsed) end
		end

		local version = old_version
		if policy_fingerprint(old_policy) ~= policy_fingerprint(new_policy) then
			version = old_version + 1
		end
		if version < 1 then version = 1 end
		new_policy.version = version

		gw.policy = new_policy
		local ok, write_error = write_gateway_json(GATEWAY_CONFIG, gw)
		if not ok then
			err_status, err_code, err_msg = 500, "write_failed", "写入网关配置失败：" .. tostring(write_error)
			return
		end

		if not restart_gateway() then
			-- 新策略导致网关无法启动：恢复保存前的完整文件并重启旧配置。
			local restored
			if old_raw then
				restored = write_atomic(GATEWAY_CONFIG, old_raw)
			else
				gw.policy = old_policy
				restored = write_gateway_json(GATEWAY_CONFIG, gw)
			end
			local rollback_running = restart_gateway()
			err_status, err_code = 500, "restart_failed"
			if restored and rollback_running then
				err_msg = "网关服务重启失败，已恢复为保存前的策略并重新启动服务。请在 OpenWrt 上检查 wvtun 服务后重试"
			elseif restored then
				err_msg = "网关服务重启失败，已恢复为保存前的策略，但服务仍未运行。请在 OpenWrt 上检查 wvtun 服务"
			else
				err_msg = "网关服务重启失败，且保存前的策略恢复失败，请立即登录 OpenWrt 检查 /etc/wvtun/gateway.json 与 wvtun 服务"
			end
			return
		end
		saved_policy = new_policy
	end)
	if not lock_ok then
		action_error(500, "lock_failed", "获取文件锁失败，已拒绝无锁写入：" .. tostring(lock_err))
		return
	end

	if err_status then
		action_error(err_status, err_code, err_msg)
		return
	end

	luci.http.status(200, "OK")
	luci.http.header("Cache-Control", "no-store, no-cache, must-revalidate")
	luci.http.prepare_content("application/json")
	luci.http.write("{"
		.. "\"ok\":true,"
		.. "\"policy\":" .. policy_json(saved_policy) .. ","
		.. "\"restarted\":true"
		.. "}")
end
