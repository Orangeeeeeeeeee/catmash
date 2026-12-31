(function () {
	"use strict";

	var app = document.getElementById("wvtun-app");
	if (!app) return;

	var token = app.getAttribute("data-token") || "";
	var base = app.getAttribute("data-base") || "/cgi-bin/luci/admin/services/wvtun";
	var dataUrl = base + "/data";
	var approveUrl = base + "/approve";
	var reapproveUrl = base + "/reapprove";
	var rejectUrl = base + "/reject";
	var removeUrl = base + "/remove";
	var revealUrl = base + "/reveal";
	var policyUrl = base + "/policy";
	var AUTO_REFRESH_MS = 5000;
	var AUTO_ERROR_MS = 10000;
	var SVG_NS = "http://www.w3.org/2000/svg";
	var XLINK_NS = "http://www.w3.org/1999/xlink";
	var MASKED_TOKEN = "\u2022\u2022\u2022\u2022 \u2022\u2022\u2022\u2022 \u2022\u2022\u2022\u2022 \u2022\u2022\u2022\u2022";

	var el = {
		shell: app.querySelector(".wv-shell"),
		gwPill: document.getElementById("wv-gw-pill"),
		gwDot: document.getElementById("wv-gw-dot"),
		gwPillText: document.getElementById("wv-gw-pill-text"),
		refresh: document.getElementById("wv-refresh"),
		error: document.getElementById("wv-error"),
		errorTitle: document.getElementById("wv-error-title"),
		errorMessage: document.getElementById("wv-error-message"),
		errorRetry: document.getElementById("wv-error-retry"),
		statPending: document.getElementById("wv-stat-pending"),
		statClients: document.getElementById("wv-stat-clients"),
		statGateway: document.getElementById("wv-stat-gateway"),
		statGatewaySub: document.getElementById("wv-stat-gateway-sub"),
		statWan: document.getElementById("wv-stat-wan"),
		statPort: document.getElementById("wv-stat-port"),
		statTunnel: document.getElementById("wv-stat-tunnel"),
		statPolicyVersion: document.getElementById("wv-stat-policy-version"),
		countPending: document.getElementById("wv-pending-count"),
		countClients: document.getElementById("wv-clients-count"),
		pending: document.getElementById("wv-pending"),
		clients: document.getElementById("wv-clients"),
		lastUpdated: document.getElementById("wv-last-updated"),
		toast: document.getElementById("wv-toast"),
		announcer: document.getElementById("wv-announcer"),
		modal: document.getElementById("wv-modal"),
		modalIcon: document.getElementById("wv-modal-icon"),
		modalTitle: document.getElementById("wv-modal-title"),
		modalBody: document.getElementById("wv-modal-body"),
		modalActions: document.getElementById("wv-modal-actions"),
		policyForm: document.getElementById("wv-policy-form"),
		policyRoutes: document.getElementById("wv-policy-routes"),
		policyDns: document.getElementById("wv-policy-dns"),
		policyMtu: document.getElementById("wv-policy-mtu"),
		policySave: document.getElementById("wv-policy-save"),
		policyReset: document.getElementById("wv-policy-reset"),
		policyStatus: document.getElementById("wv-policy-status"),
		policyVersion: document.getElementById("wv-policy-version"),
		policyEmpty: document.getElementById("wv-policy-empty")
	};
	el.modalBackdrop = el.modal ? el.modal.querySelector(".wv-modal-backdrop") : null;

	var state = {
		data: null,
		hasLoaded: false,
		lastSig: "",
		loading: false,
		timer: null,
		toastTimer: null,
		announceTimer: null,
		lastUpdated: null,
		prevPendingIds: null,
		liveTimeEls: [],
		revealed: {},
		tokens: {},
		modalOpen: false,
		modalBusy: false,
		returnFocus: null,
		reloadRequested: false,
		policy: {
			loaded: false,
			loadFailed: false,
			policy: null,
			snapshot: { routes: "", dns: "", mtu: "" },
			dirty: false,
			focused: false,
			saving: false,
			error: "",
			savedVersion: null,
			refocus: false
		}
	};

	function clearNode(parent) {
		while (parent.firstChild) parent.removeChild(parent.firstChild);
	}

	function node(tag, className, text) {
		var element = document.createElement(tag);
		if (className) element.className = className;
		if (text !== undefined && text !== null) element.textContent = String(text);
		return element;
	}

	function icon(name) {
		var svg = document.createElementNS(SVG_NS, "svg");
		svg.setAttribute("class", "wv-icon");
		svg.setAttribute("aria-hidden", "true");
		svg.setAttribute("focusable", "false");
		var use = document.createElementNS(SVG_NS, "use");
		use.setAttribute("href", "#i-" + name);
		use.setAttributeNS(XLINK_NS, "xlink:href", "#i-" + name);
		svg.appendChild(use);
		return svg;
	}

	function createButton(label, options) {
		options = options || {};
		var button = node("button", "wv-btn " + (options.variant || "wv-btn-ghost") + (options.small ? " wv-btn-small" : ""));
		button.type = "button";
		if (options.icon) button.appendChild(icon(options.icon));
		button.appendChild(node("span", "", label || ""));
		if (options.ariaLabel) button.setAttribute("aria-label", options.ariaLabel);
		if (options.onClick) {
			button.addEventListener("click", function (event) {
				options.onClick(button, event);
			});
		}
		return button;
	}

	function setText(element, text) {
		if (element) element.textContent = text === undefined || text === null ? "" : String(text);
	}

	function asNumber(value) {
		var number = Number(value);
		return isFinite(number) ? number : 0;
	}

	// 网关的 pending.json 用 RFC3339 时间字符串；同时兼容秒/毫秒时间戳。
	function toEpochMs(value) {
		if (typeof value === "number" && isFinite(value)) {
			return value > 1e12 ? value : value * 1000;
		}
		if (typeof value === "string" && value) {
			if (/^\d+(\.\d+)?$/.test(value)) {
				var numeric = Number(value);
				return numeric > 1e12 ? numeric : numeric * 1000;
			}
			var parsed = Date.parse(value);
			return isNaN(parsed) ? 0 : parsed;
		}
		return 0;
	}

	function pad2(value) {
		return value < 10 ? "0" + value : String(value);
	}

	function formatClock(date) {
		return pad2(date.getHours()) + ":" + pad2(date.getMinutes()) + ":" + pad2(date.getSeconds());
	}

	function formatDateTimeMs(ms) {
		if (!ms) return "—";
		var date = new Date(ms);
		if (isNaN(date.getTime())) return "—";
		return pad2(date.getMonth() + 1) + "-" + pad2(date.getDate()) + " " + pad2(date.getHours()) + ":" + pad2(date.getMinutes());
	}

	function relativeTimeMs(ms) {
		if (!ms) return "未知";
		var diff = Math.floor((Date.now() - ms) / 1000);
		if (diff < 5) return "刚刚";
		if (diff < 60) return diff + " 秒前";
		var minutes = Math.floor(diff / 60);
		if (minutes < 60) return minutes + " 分钟前";
		var hours = Math.floor(minutes / 60);
		if (hours < 24) return hours + " 小时前";
		return Math.floor(hours / 24) + " 天前";
	}

	function pendingTimeText(entry) {
		var ms = toEpochMs(entry && (entry.last_seen || entry.first_seen));
		if (!ms) return "请求时间未知";
		return relativeTimeMs(ms) + " · " + formatDateTimeMs(ms);
	}

	function createMetaItem(iconName, text, onTextNode) {
		var wrap = document.createElement("span");
		wrap.appendChild(icon(iconName));
		var textNode = document.createTextNode(text || "");
		wrap.appendChild(textNode);
		if (onTextNode) onTextNode(textNode);
		return wrap;
	}

	function showToast(message, isError) {
		if (!el.toast) return;
		clearTimeout(state.toastTimer);
		clearNode(el.toast);
		el.toast.appendChild(icon(isError ? "alert" : "check-circle"));
		el.toast.appendChild(node("span", "", message));
		el.toast.classList.toggle("is-error", !!isError);
		el.toast.classList.add("is-visible");
		state.toastTimer = setTimeout(function () {
			el.toast.classList.remove("is-visible");
		}, 3400);
	}

	function announce(message) {
		if (!el.announcer) return;
		clearTimeout(state.announceTimer);
		el.announcer.textContent = "";
		state.announceTimer = setTimeout(function () {
			el.announcer.textContent = message;
		}, 60);
	}

	function showError(title, message) {
		if (!el.error) return;
		setText(el.errorTitle, title || "无法读取组网状态");
		setText(el.errorMessage, message || "");
		el.error.hidden = false;
	}

	function hideError() {
		if (el.error) el.error.hidden = true;
	}

	function setRefreshing(isRefreshing) {
		if (!el.refresh) return;
		el.refresh.disabled = !!isRefreshing;
		var glyph = el.refresh.querySelector(".wv-icon");
		if (isRefreshing) {
			el.refresh.setAttribute("aria-busy", "true");
			if (glyph) glyph.classList.add("is-spinning");
		} else {
			el.refresh.removeAttribute("aria-busy");
			if (glyph) glyph.classList.remove("is-spinning");
		}
	}

	function setLastUpdated() {
		if (!el.lastUpdated) return;
		if (state.lastUpdated) {
			el.lastUpdated.textContent = "上次更新 " + formatClock(state.lastUpdated);
		} else {
			el.lastUpdated.textContent = "尚未读取状态";
		}
	}

	/* ---------------- 数据读取 ---------------- */

	function requestJson(url, options, timeoutMs) {
		options = options || {};
		var controller = typeof AbortController !== "undefined" ? new AbortController() : null;
		var timer = null;
		if (controller) {
			options.signal = controller.signal;
			timer = setTimeout(function () {
				controller.abort();
			}, timeoutMs || 10000);
		}
		return fetch(url, options).then(function (response) {
			if (timer) clearTimeout(timer);
			return response.text().then(function (text) {
				var payload = null;
				if (text) {
					try {
						payload = JSON.parse(text);
					} catch (parseError) {
						payload = null;
					}
				}
				if (!response.ok) {
					var message = payload && payload.message ? payload.message : "服务器返回错误（HTTP " + response.status + "）";
					var httpError = new Error(message);
					httpError.status = response.status;
					httpError.code = payload && payload.error ? payload.error : "";
					throw httpError;
				}
				if (!payload) {
					var formatError = new Error("无法解析服务器响应，登录状态可能已失效，请刷新页面后重试");
					formatError.status = response.status;
					throw formatError;
				}
				return payload;
			}).catch(function (error) {
				if (timer) clearTimeout(timer);
				throw error;
			});
		}, function (error) {
			if (timer) clearTimeout(timer);
			if (error && error.name === "AbortError") {
				var timeoutError = new Error("请求超时，路由器没有在限定时间内响应");
				timeoutError.code = "timeout";
				throw timeoutError;
			}
			var networkError = new Error("网络连接失败，请检查与路由器的连接");
			networkError.code = "network";
			throw networkError;
		});
	}

	function scheduleNext(delay) {
		if (state.timer) {
			clearTimeout(state.timer);
			state.timer = null;
		}
		if (document.hidden || state.modalOpen) return;
		state.timer = setTimeout(function () {
			load({ manual: false });
		}, delay);
	}

	function load(options) {
		options = options || {};
		if (state.loading) return;
		state.loading = true;
		if (state.timer) {
			clearTimeout(state.timer);
			state.timer = null;
		}
		if (options.manual) setRefreshing(true);

		requestJson(dataUrl, {
			method: "GET",
			cache: "no-store",
			credentials: "same-origin",
			headers: { "Accept": "application/json" }
		}, 10000).then(function (payload) {
			state.loading = false;
			if (options.manual) setRefreshing(false);
			handleData(payload);
			scheduleNext(AUTO_REFRESH_MS);
			if (state.reloadRequested) {
				state.reloadRequested = false;
				load({ manual: false });
			}
		}, function (error) {
			state.loading = false;
			if (options.manual) setRefreshing(false);
			handleLoadError(error);
			scheduleNext(AUTO_ERROR_MS);
			if (state.reloadRequested) {
				state.reloadRequested = false;
				load({ manual: false });
			}
		});
	}

	function manualRefresh() {
		if (state.loading) return;
		load({ manual: true });
	}

	function handleLoadError(error) {
		var title = "无法读取组网状态";
		var message = error && error.message ? error.message : "请稍后重试";
		if (error && error.status === 403) {
			title = "页面凭据已失效";
			message = "请刷新整个页面后重新读取状态。";
		}
		if (!state.policy.loaded) state.policy.loadFailed = true;
		renderPolicyStatus();
		showError(title, message);
		if (!state.hasLoaded) renderUnavailable();
	}

	function normalizePolicy(raw) {
		if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
		var routes = [];
		if (Array.isArray(raw.routes)) {
			raw.routes.forEach(function (route) {
				if (typeof route === "string" && route.trim()) routes.push(route.trim());
			});
		}
		var dns = [];
		if (Array.isArray(raw.dns)) {
			raw.dns.forEach(function (server) {
				if (typeof server === "string" && server.trim()) dns.push(server.trim());
			});
		}
		var version = typeof raw.version === "number" && isFinite(raw.version) ? raw.version : null;
		var mtuNumber = typeof raw.mtu === "number" ? raw.mtu : Number(raw.mtu);
		var mtu = isFinite(mtuNumber) && mtuNumber > 0 ? mtuNumber : null;
		return { version: version, routes: routes, dns: dns, mtu: mtu };
	}

	function normalizeData(payload) {
		var pending = payload && Array.isArray(payload.pending) ? payload.pending : [];
		var clients = payload && Array.isArray(payload.clients) ? payload.clients : [];
		var gateway = payload && payload.gateway && typeof payload.gateway === "object" ? payload.gateway : {};
		var policy = normalizePolicy(payload && payload.policy);
		pending = pending.filter(function (entry) {
			return entry && typeof entry === "object";
		});
		clients = clients.filter(function (entry) {
			return entry && typeof entry === "object";
		});
		return { pending: pending, clients: clients, gateway: gateway, policy: policy };
	}

	function dataSignature(data) {
		return JSON.stringify({
			pending: data.pending.map(function (entry) {
				return [entry.id, entry.remote_addr, entry.first_seen, entry.last_seen, entry.pair_hint, entry.stale];
			}),
			clients: data.clients.map(function (entry) {
				return [entry.id, entry.ip, entry.has_token === true || Boolean(entry.token), entry.pair_claim_status];
			}),
			gateway: [
				data.gateway.running === true,
				data.gateway.wan_host || "",
				data.gateway.port || 18443,
				typeof data.gateway.tun_addr === "string" ? data.gateway.tun_addr : ""
			],
			policyVersion: data.policy && typeof data.policy.version === "number" ? data.policy.version : null
		});
	}

	function handleData(payload) {
		var data = normalizeData(payload);
		var firstLoad = !state.hasLoaded;
		var changed = dataSignature(data) !== state.lastSig;

		var previousIds = state.prevPendingIds || {};
		var nextIds = {};
		var newPendingCount = 0;
		data.pending.forEach(function (entry) {
			var id = String(entry.id || "");
			if (!id) return;
			nextIds[id] = true;
			if (!firstLoad && !previousIds[id]) newPendingCount++;
		});

		state.data = data;
		state.hasLoaded = true;
		state.lastUpdated = new Date();
		state.prevPendingIds = nextIds;
		hideError();
		applyPolicyFromServer(data.policy);

		if (changed) {
			state.lastSig = dataSignature(data);
			renderAll(data);
		} else {
			updateLiveTimes(data.pending);
			setLastUpdated();
		}

		if (newPendingCount > 0) {
			var announcement = "有 " + newPendingCount + " 台新设备等待审批";
			announce(announcement);
			showToast(announcement, false);
		}
	}

	/* ---------------- 渲染 ---------------- */

	function renderEmpty(container, options) {
		clearNode(container);
		var wrapper = node("div", "wv-empty");
		var iconWrap = node("div", "wv-empty-icon");
		iconWrap.appendChild(icon(options.icon || "info"));
		wrapper.appendChild(iconWrap);
		wrapper.appendChild(node("div", "wv-empty-title", options.title));
		if (options.text) wrapper.appendChild(node("div", "wv-empty-text", options.text));
		if (options.action) {
			var actions = node("div", "wv-empty-actions");
			actions.appendChild(createButton(options.action.label, options.action));
			wrapper.appendChild(actions);
		}
		container.appendChild(wrapper);
	}

	function renderUnavailable() {
		setText(el.statPending, "—");
		setText(el.statClients, "—");
		setText(el.statGateway, "—");
		setText(el.statGatewaySub, "无法读取");
		setText(el.statWan, "—");
		setText(el.statPort, "—");
		setText(el.statTunnel, "—");
		setText(el.statPolicyVersion, "—");
		setText(el.countPending, "—");
		setText(el.countClients, "—");
		if (el.statGateway) {
			el.statGateway.classList.remove("wv-text-success", "wv-text-danger");
		}
		if (el.gwDot) el.gwDot.className = "wv-dot is-muted";
		setText(el.gwPillText, "状态未知");
		renderEmpty(el.pending, {
			icon: "alert",
			title: "暂时无法读取待审批设备",
			text: "请检查网络连接或登录状态，然后重试。",
			action: { label: "重试", icon: "refresh", onClick: manualRefresh }
		});
		renderEmpty(el.clients, {
			icon: "alert",
			title: "暂时无法读取已配对设备",
			text: "读取失败不会影响已经生效的隧道配置。",
			action: { label: "重试", icon: "refresh", onClick: manualRefresh }
		});
		setText(el.lastUpdated, "状态读取失败");
	}

	function renderAll(data) {
		var pending = data.pending;
		var clients = data.clients;
		var gateway = data.gateway;
		var running = gateway.running === true;
		var wanHost = typeof gateway.wan_host === "string" ? gateway.wan_host : "";
		var port = gateway.port ? String(gateway.port) : "18443";

		setText(el.statPending, String(pending.length));
		setText(el.statClients, String(clients.length));
		setText(el.countPending, String(pending.length));
		setText(el.countClients, String(clients.length));

		setText(el.statGateway, running ? "运行中" : "已停止");
		setText(el.statGatewaySub, running ? "OpenWrt 隧道服务" : "请检查 wvtun 服务");
		if (el.statGateway) {
			el.statGateway.classList.remove("wv-text-success", "wv-text-danger");
			el.statGateway.classList.add(running ? "wv-text-success" : "wv-text-danger");
		}
		setText(el.statWan, wanHost || "未获取");
		setText(el.statPort, wanHost ? "TCP 端口 " + port : "等待 WAN 地址");
		setText(el.statTunnel, typeof gateway.tun_addr === "string" && gateway.tun_addr ? gateway.tun_addr : "未配置");
		var policyVersion = data.policy && typeof data.policy.version === "number" ? data.policy.version : null;
		setText(el.statPolicyVersion, policyVersion !== null ? "v" + policyVersion : "未配置");
		if (el.gwDot) el.gwDot.className = "wv-dot " + (running ? "is-green" : "is-red");
		setText(el.gwPillText, running ? "网关运行中" : "网关未运行");

		renderPendingList(pending);
		renderClientsList(clients);
		setLastUpdated();
	}

	function renderPendingList(pending) {
		clearNode(el.pending);
		state.liveTimeEls = [];
		var entries = pending.slice().sort(function (a, b) {
			return toEpochMs(b.last_seen || b.first_seen) - toEpochMs(a.last_seen || a.first_seen);
		});
		if (!entries.length) {
			renderEmpty(el.pending, {
				icon: "clock",
				title: "目前没有待审批设备",
				text: "让手机或电脑在客户端发起配对，新设备会自动出现在这里。",
				action: { label: "刷新状态", icon: "refresh", onClick: manualRefresh }
			});
			return;
		}
		entries.forEach(function (entry) {
			el.pending.appendChild(buildPendingItem(entry));
		});
	}

	function buildPendingItem(entry) {
		var id = String(entry.id || "");
		var item = node("article", "wv-item is-pending");
		var main = node("div", "wv-item-main");
		var avatar = node("div", "wv-item-avatar");
		avatar.appendChild(icon("devices"));
		main.appendChild(avatar);

		var info = node("div", "wv-item-info");
		var titleLine = node("div", "wv-item-title-line");
		titleLine.appendChild(node("span", "wv-item-title wv-mono", id));
		titleLine.appendChild(node("span", "wv-chip is-amber", "待审批"));
		info.appendChild(titleLine);

		var meta = node("div", "wv-item-meta");
		var liveRef = { id: id, textNode: null };
		meta.appendChild(createMetaItem("clock", pendingTimeText(entry), function (textNode) {
			liveRef.textNode = textNode;
		}));
		if (entry.remote_addr) meta.appendChild(createMetaItem("globe", String(entry.remote_addr)));
		if (entry.pair_hint) meta.appendChild(createMetaItem("key", "核对码 " + String(entry.pair_hint).toUpperCase()));
		if (entry.stale) {
			var staleChip = node("span", "wv-chip is-amber", entry.expired ? "已过期" : "非新鲜");
			meta.appendChild(staleChip);
		}
		info.appendChild(meta);
		main.appendChild(info);
		item.appendChild(main);

		var actions = node("div", "wv-item-actions");
		actions.appendChild(createButton("拒绝", {
			variant: "wv-btn-danger-ghost",
			small: true,
			icon: "x-circle",
			onClick: function () {
				openRejectConfirm(entry);
			}
		}));
		actions.appendChild(createButton("批准", {
			variant: "wv-btn-primary",
			small: true,
			icon: "check",
			onClick: function () {
				openApproveConfirm(entry);
			}
		}));
		item.appendChild(actions);
		if (liveRef.textNode) state.liveTimeEls.push(liveRef);
		return item;
	}

	function updateLiveTimes(pending) {
		if (!state.liveTimeEls.length) return;
		var byId = {};
		pending.forEach(function (entry) {
			byId[String(entry.id || "")] = entry;
		});
		state.liveTimeEls.forEach(function (ref) {
			var entry = byId[ref.id];
			if (entry && ref.textNode) ref.textNode.nodeValue = pendingTimeText(entry);
		});
	}

	function renderClientsList(clients) {
		clearNode(el.clients);
		if (!clients.length) {
			renderEmpty(el.clients, {
				icon: "shield",
				title: "还没有已配对设备",
				text: "批准第一台设备后，它的虚拟地址和访问令牌会显示在这里。",
				action: { label: "刷新状态", icon: "refresh", onClick: manualRefresh }
			});
			return;
		}
		clients.forEach(function (client) {
			el.clients.appendChild(buildClientItem(client));
		});
	}

	function fetchClientToken(id) {
		if (state.tokens[id]) return Promise.resolve(state.tokens[id]);
		return postAction(revealUrl, id, 10000).then(function (result) {
			var value = result && typeof result.token === "string" ? result.token : "";
			if (!value) throw new Error("服务器未返回令牌");
			state.tokens[id] = value;
			return value;
		});
	}

	function buildClientItem(client) {
		var id = String(client.id || "");
		var inlineToken = typeof client.token === "string" ? client.token : "";
		if (inlineToken) state.tokens[id] = inlineToken;
		var hasToken = inlineToken !== "" || client.has_token === true;
		var item = node("article", "wv-item is-client");
		var main = node("div", "wv-item-main");
		var avatar = node("div", "wv-item-avatar");
		avatar.appendChild(icon("shield"));
		main.appendChild(avatar);

		var info = node("div", "wv-item-info");
		var titleLine = node("div", "wv-item-title-line");
		titleLine.appendChild(node("span", "wv-item-title wv-mono", id || "未命名设备"));
		titleLine.appendChild(node("span", "wv-chip is-green", "已配对"));
		if (client.pair_claim_status === "expired") {
			titleLine.appendChild(node("span", "wv-chip is-amber", "配对凭据过期"));
		} else if (client.pair_claim_status === "active") {
			titleLine.appendChild(node("span", "wv-chip is-blue", "可重新领取"));
		}
		info.appendChild(titleLine);

		if (client.ip) {
			var meta = node("div", "wv-item-meta");
			meta.appendChild(createMetaItem("wifi", "虚拟地址 " + String(client.ip)));
			info.appendChild(meta);
		}

		var tokenRow = node("div", "wv-token-row");
		var tokenEl = node("code", "wv-token");
		tokenRow.appendChild(tokenEl);
		info.appendChild(tokenRow);
		main.appendChild(info);
		item.appendChild(main);

		var copyButton = createButton("复制令牌", {
			variant: "wv-btn-ghost",
			small: true,
			icon: "copy",
			onClick: function () {
				copyButton.disabled = true;
				fetchClientToken(id).then(function (value) {
					copyToken(value);
				}, function (error) {
					showToast(error && error.message ? error.message : "读取令牌失败", true);
				}).then(function () {
					copyButton.disabled = !hasToken;
				});
			}
		});
		var toggleButton = createButton("显示令牌", {
			variant: "wv-btn-ghost",
			small: true,
			icon: "eye",
			onClick: function () {
				if (state.revealed[id]) {
					state.revealed[id] = false;
					delete state.tokens[id];
					syncToken();
					toggleButton.focus();
					return;
				}
				toggleButton.disabled = true;
				fetchClientToken(id).then(function () {
					state.revealed[id] = true;
					syncToken();
				}, function (error) {
					showToast(error && error.message ? error.message : "读取令牌失败", true);
				}).then(function () {
					toggleButton.disabled = !hasToken;
					toggleButton.focus();
				});
			}
		});

		function syncToken() {
			var shown = !!state.revealed[id];
			var value = state.tokens[id] || "";
			tokenEl.textContent = shown ? (value || "（服务器未返回令牌）") : MASKED_TOKEN;
			tokenEl.classList.toggle("is-masked", !shown);
			tokenEl.setAttribute("aria-label", shown ? "访问令牌已显示，可使用复制令牌按钮复制" : "访问令牌已隐藏");
			clearNode(toggleButton);
			toggleButton.appendChild(icon(shown ? "eye-off" : "eye"));
			toggleButton.appendChild(node("span", "", shown ? "隐藏令牌" : "显示令牌"));
			toggleButton.setAttribute("aria-pressed", shown ? "true" : "false");
		}
		if (!hasToken) {
			copyButton.disabled = true;
			toggleButton.disabled = true;
		}
		syncToken();

		var removeButton = createButton("删除", {
			variant: "wv-btn-danger-ghost",
			small: true,
			icon: "trash",
			ariaLabel: id ? ("删除已配对设备 " + id) : "删除已配对设备",
			onClick: function () {
				openRemoveConfirm(client);
			}
		});
		if (!id) removeButton.disabled = true;

		var actions = node("div", "wv-item-actions");
		actions.appendChild(copyButton);
		actions.appendChild(toggleButton);
		if (client.pair_claim_status === "expired" && id) {
			var reapproveButton = createButton("重新批准", {
				variant: "wv-btn-primary",
				small: true,
				icon: "check",
				ariaLabel: id ? ("重新批准设备 " + id) : "重新批准设备",
				onClick: function () {
					openReapproveConfirm(client);
				}
			});
			actions.appendChild(reapproveButton);
		}
		actions.appendChild(removeButton);
		item.appendChild(actions);
		return item;
	}

	/* ---------------- 令牌与剪贴板 ---------------- */

	function fallbackCopy(text) {
		var textarea = document.createElement("textarea");
		textarea.value = text;
		textarea.setAttribute("readonly", "");
		textarea.style.position = "fixed";
		textarea.style.top = "0";
		textarea.style.left = "-9999px";
		textarea.style.opacity = "0";
		document.body.appendChild(textarea);
		textarea.select();
		textarea.setSelectionRange(0, textarea.value.length);
		var copied = false;
		try {
			copied = document.execCommand("copy");
		} catch (error) {
			copied = false;
		}
		document.body.removeChild(textarea);
		return copied;
	}

	function copyText(text) {
		if (!text) return Promise.resolve(false);
		if (navigator.clipboard && window.isSecureContext) {
			return navigator.clipboard.writeText(text).then(function () {
				return true;
			}, function () {
				return fallbackCopy(text);
			});
		}
		return Promise.resolve(fallbackCopy(text));
	}

	function copyToken(value) {
		if (!value) {
			showToast("没有可复制的令牌", true);
			return;
		}
		copyText(value).then(function (copied) {
			if (copied) {
				showToast("已复制访问令牌", false);
			} else {
				showToast("复制失败，请手动选择令牌文本", true);
			}
		});
	}

	/* ---------------- 弹窗 ---------------- */

	function detailRow(label, value, mono) {
		var row = node("div", "wv-modal-row");
		row.appendChild(node("span", "wv-modal-label", label));
		row.appendChild(node("span", "wv-modal-value" + (mono ? " wv-mono" : ""), value));
		return row;
	}

	function modalNote(text, isError) {
		var note = node("div", isError ? "wv-modal-error" : "wv-modal-note");
		note.appendChild(icon(isError ? "alert" : "info"));
		note.appendChild(node("span", "", text));
		return note;
	}

	function textWithStrong(prefix, strongText, suffix) {
		var paragraph = node("p", "wv-modal-text");
		paragraph.appendChild(document.createTextNode(prefix));
		paragraph.appendChild(node("strong", "", strongText));
		paragraph.appendChild(document.createTextNode(suffix));
		return paragraph;
	}

	function setModalBusy(busyButton, busyLabel) {
		state.modalBusy = true;
		if (el.modal) el.modal.setAttribute("aria-busy", "true");
		if (!el.modal) return;
		var buttons = el.modal.querySelectorAll("button");
		for (var i = 0; i < buttons.length; i++) {
			buttons[i].disabled = true;
		}
		if (busyButton) {
			var label = busyButton.querySelector("span");
			if (label) label.textContent = busyLabel;
		}
	}

	function getModalFocusable() {
		if (!el.modal) return [];
		var selectors = "button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex='-1'])";
		var candidates = el.modal.querySelectorAll(selectors);
		var result = [];
		for (var i = 0; i < candidates.length; i++) {
			var candidate = candidates[i];
			if (candidate.hidden) continue;
			if (candidate.getClientRects().length > 0) result.push(candidate);
		}
		return result;
	}

	function openModal(options) {
		if (!el.modal) return;
		var wasOpen = state.modalOpen;
		if (!wasOpen) {
			state.returnFocus = document.activeElement;
			state.modalOpen = true;
			if (state.timer) {
				clearTimeout(state.timer);
				state.timer = null;
			}
			document.body.classList.add("wv-modal-open");
		}
		state.modalBusy = false;
		el.modal.removeAttribute("aria-busy");

		el.modalIcon.className = "wv-modal-icon is-" + (options.tone || "blue");
		clearNode(el.modalIcon);
		el.modalIcon.appendChild(icon(options.icon || "info"));
		setText(el.modalTitle, options.title || "");
		clearNode(el.modalBody);
		var bodyItems = Array.isArray(options.body) ? options.body : (options.body ? [options.body] : []);
		bodyItems.forEach(function (bodyItem) {
			if (bodyItem) el.modalBody.appendChild(bodyItem);
		});
		clearNode(el.modalActions);
		var actions = options.actions || [];
		actions.forEach(function (action) {
			var button = createButton(action.label, {
				variant: action.variant,
				icon: action.icon,
				onClick: function (buttonElement, event) {
					if (action.onClick) action.onClick(buttonElement, event);
				}
			});
			if (action.autofocus) button.setAttribute("data-autofocus", "true");
			el.modalActions.appendChild(button);
		});

		el.modal.hidden = false;
		var card = el.modal.querySelector(".wv-modal-card");
		if (card) card.scrollTop = 0;
		var focusTarget = el.modalActions.querySelector("[data-autofocus]") || el.modalActions.querySelector("button") || card;
		if (focusTarget && typeof focusTarget.focus === "function") {
			try {
				focusTarget.focus({ preventScroll: true });
			} catch (focusError) {
				focusTarget.focus();
			}
		}
		if (!wasOpen && el.shell) {
			el.shell.inert = true;
			el.shell.setAttribute("inert", "");
			el.shell.setAttribute("aria-hidden", "true");
		}
	}

	function closeModal(refresh) {
		if (!state.modalOpen || state.modalBusy || !el.modal) return;
		state.modalOpen = false;
		el.modal.hidden = true;
		document.body.classList.remove("wv-modal-open");
		if (el.shell) {
			el.shell.inert = false;
			el.shell.removeAttribute("inert");
			el.shell.removeAttribute("aria-hidden");
		}
		var target = state.returnFocus;
		state.returnFocus = null;
		if (!target || !document.body.contains(target) || typeof target.focus !== "function") {
			target = el.refresh;
		}
		if (target && typeof target.focus === "function") {
			try {
				target.focus({ preventScroll: true });
			} catch (focusError) {
				target.focus();
			}
		}
		clearNode(el.modalBody);
		clearNode(el.modalActions);
		setText(el.modalTitle, "");
		clearNode(el.modalIcon);
		el.modalIcon.className = "wv-modal-icon";
		if (refresh) {
			load({ manual: false });
		} else {
			scheduleNext(AUTO_REFRESH_MS);
		}
	}

	function postAction(url, id, timeoutMs, extra) {
		var params = new URLSearchParams();
		params.set("token", token);
		params.set("id", id);
		if (extra && typeof extra === "object") {
			Object.keys(extra).forEach(function (key) {
				var value = extra[key];
				if (value !== undefined && value !== null) params.set(key, String(value));
			});
		}
		return requestJson(url, {
			method: "POST",
			credentials: "same-origin",
			cache: "no-store",
			headers: {
				"Accept": "application/json",
				"Content-Type": "application/x-www-form-urlencoded; charset=UTF-8"
			},
			body: params.toString()
		}, timeoutMs || 15000).then(function (payload) {
			if (!payload || payload.ok === false) {
				var apiError = new Error(payload && payload.message ? payload.message : "服务器拒绝了请求");
				apiError.code = payload && payload.error ? payload.error : "";
				throw apiError;
			}
			return payload;
		});
	}

	function openApproveConfirm(entry) {
		var id = String(entry.id || "");
		var pairHint = entry && entry.pair_hint ? String(entry.pair_hint).toLowerCase() : "";
		var body = [];
		body.push(textWithStrong("设备 ", id, " 正在请求加入 WebVPN 组网。批准后将分配一个虚拟地址，并生成专属访问令牌。"));
		var detail = node("div", "wv-modal-detail");
		detail.appendChild(detailRow("设备 ID", id, true));
		if (entry.remote_addr) detail.appendChild(detailRow("来源地址", String(entry.remote_addr), false));
		var seenMs = toEpochMs(entry.last_seen || entry.first_seen);
		if (seenMs) detail.appendChild(detailRow("最近请求", relativeTimeMs(seenMs) + "（" + formatDateTimeMs(seenMs) + "）", false));
		if (pairHint) detail.appendChild(detailRow("核对码", pairHint.toUpperCase(), true));
		body.push(detail);
		if (pairHint) {
			body.push(modalNote("请让设备操作者读出客户端显示的 8 位核对码，并在下方输入确认；核对码不匹配时无法批准。", false));
			var inputWrap = node("div", "wv-field");
			var label = node("label", "", "输入 8 位核对码确认");
			var input = node("input", "wv-input");
			input.type = "text";
			input.autocomplete = "off";
			input.spellcheck = false;
			input.maxLength = 8;
			input.placeholder = pairHint.toUpperCase();
			input.setAttribute("aria-label", "输入 8 位核对码确认");
			inputWrap.appendChild(label);
			inputWrap.appendChild(input);
			var hintLine = node("p", "wv-modal-error");
			hintLine.hidden = true;
			hintLine.textContent = "核对码不匹配";
			inputWrap.appendChild(hintLine);
			body.push(inputWrap);
		} else {
			body.push(modalNote("该待审批请求缺少合法核对码，无法批准；请等待客户端重新发起配对。", true));
		}
		body.push(modalNote("批准会重启网关服务，当前在线设备会短暂断开并自动重连。", false));

		openModal({
			title: "批准这台设备？",
			icon: "shield",
			tone: "amber",
			body: body,
			actions: [
				{
					label: "取消",
					variant: "wv-btn-ghost",
					autofocus: true,
					onClick: function () {
						closeModal(true);
					}
				},
				{
					label: "批准并发放令牌",
					variant: "wv-btn-primary",
					icon: "check",
					onClick: function (button) {
						if (pairHint) {
							var value = String(input.value || "").trim().toLowerCase();
							if (value !== pairHint) {
								hintLine.hidden = false;
								input.focus();
								return;
							}
							hintLine.hidden = true;
						}
						doApprove(id, button, pairHint);
					}
				}
			]
		});
		if (pairHint && input) {
			var approveButton = el.modalActions.querySelector(".wv-btn-primary");
			if (approveButton) approveButton.disabled = true;
			input.addEventListener("input", function () {
				var value = String(input.value || "").trim().toLowerCase();
				if (approveButton) approveButton.disabled = (value !== pairHint);
				hintLine.hidden = (value === "" || value === pairHint);
			});
			setTimeout(function () { try { input.focus(); } catch (e) {} }, 0);
		}
	}

	function openRejectConfirm(entry) {
		var id = String(entry.id || "");
		var body = [];
		body.push(textWithStrong("将移除设备 ", id, " 的配对请求。"));
		var detail = node("div", "wv-modal-detail");
		detail.appendChild(detailRow("设备 ID", id, true));
		if (entry.remote_addr) detail.appendChild(detailRow("来源地址", String(entry.remote_addr), false));
		body.push(detail);
		body.push(modalNote("拒绝后该设备不会获得令牌。如果客户端仍在轮询，它会在几秒后重新出现在待审批列表中。", false));

		openModal({
			title: "拒绝这台设备？",
			icon: "x-circle",
			tone: "danger",
			body: body,
			actions: [
				{
					label: "取消",
					variant: "wv-btn-ghost",
					autofocus: true,
					onClick: function () {
						closeModal(true);
					}
				},
				{
					label: "拒绝请求",
					variant: "wv-btn-danger",
					icon: "x",
					onClick: function (button) {
						doReject(id, button);
					}
				}
			]
		});
	}

	function openReapproveConfirm(client) {
		var id = String(client.id || "");
		var body = [];
		body.push(textWithStrong("将为已配对设备 ", id, " 重新设置配对凭据有效期，设备继续使用原有配对码即可自动领取。"));
		var detail = node("div", "wv-modal-detail");
		detail.appendChild(detailRow("设备 ID", id, true));
		if (client.ip) detail.appendChild(detailRow("虚拟地址", String(client.ip), true));
		if (client.pair_claim_hint) detail.appendChild(detailRow("核对码", String(client.pair_claim_hint).toUpperCase(), true));
		body.push(detail);
		body.push(modalNote("重新批准会重启网关服务，当前在线设备会短暂断开并自动重连；不会删除设备或撤销令牌。", false));

		openModal({
			title: "重新批准这台设备？",
			icon: "check-circle",
			tone: "amber",
			body: body,
			actions: [
				{
					label: "取消",
					variant: "wv-btn-ghost",
					autofocus: true,
					onClick: function () {
						closeModal(true);
					}
				},
				{
					label: "重新批准",
					variant: "wv-btn-primary",
					icon: "check",
					onClick: function (button) {
						doReapprove(id, button);
					}
				}
			]
		});
	}

	function doReapprove(id, button) {
		if (state.modalBusy) return;
		setModalBusy(button, "正在重新批准…");
		postAction(reapproveUrl, id, 30000).then(function () {
			state.modalBusy = false;
			state.returnFocus = null;
			closeModal(true);
			showToast("已重新批准设备 " + id, false);
			announce("已重新批准设备 " + id);
		}, function (error) {
			state.modalBusy = false;
			state.returnFocus = null;
			openActionError(error, "reapprove", id);
		});
	}

	function openRemoveConfirm(client) {
		var id = String(client.id || "");
		var ip = client && client.ip ? String(client.ip) : "";
		var isLast = state.data && Array.isArray(state.data.clients) && state.data.clients.length === 1;
		var body = [];
		body.push(textWithStrong("将删除已配对设备 ", id, "，并立即撤销其访问令牌。"));
		var detail = node("div", "wv-modal-detail");
		detail.appendChild(detailRow("设备 ID", id, true));
		if (ip) detail.appendChild(detailRow("虚拟地址", ip, true));
		body.push(detail);
		body.push(modalNote("删除会重启网关服务，当前在线设备会短暂断开并自动重连；该设备的现有令牌会立即失效，如需重新接入必须重新配对并审批。", false));
		if (isLast) {
			body.push(modalNote("这是最后一台已配对设备。删除后网关会继续运行，需重新批准新设备后才能接入。", false));
		}

		openModal({
			title: "删除这台已配对设备？",
			icon: "trash",
			tone: "danger",
			body: body,
			actions: [
				{
					label: "取消",
					variant: "wv-btn-ghost",
					autofocus: true,
					onClick: function () {
						closeModal(true);
					}
				},
				{
					label: "删除设备",
					variant: "wv-btn-danger",
					icon: "trash",
					onClick: function (button) {
						doRemove(id, button);
					}
				}
			]
		});
	}

	function doApprove(id, button, pairHint) {
		if (state.modalBusy) return;
		setModalBusy(button, "正在批准…");
		postAction(approveUrl, id, 15000, pairHint ? { pair_hint: pairHint } : null).then(function (result) {
			state.modalBusy = false;
			state.returnFocus = null;
			openSuccessModal(result, id);
		}, function (error) {
			state.modalBusy = false;
			state.returnFocus = null;
			openActionError(error, "approve", id);
		});
	}

	function doReject(id, button) {
		if (state.modalBusy) return;
		setModalBusy(button, "正在拒绝…");
		postAction(rejectUrl, id).then(function () {
			state.modalBusy = false;
			state.returnFocus = null;
			closeModal(true);
			showToast("已拒绝设备 " + id, false);
		}, function (error) {
			state.modalBusy = false;
			state.returnFocus = null;
			openActionError(error, "reject", id);
		});
	}

	function doRemove(id, button) {
		if (state.modalBusy) return;
		setModalBusy(button, "正在删除…");
		postAction(removeUrl, id, 30000).then(function () {
			state.modalBusy = false;
			state.returnFocus = null;
			delete state.revealed[id];
			delete state.tokens[id];
			closeModal(true);
			showToast("已删除设备 " + id, false);
			announce("已删除设备 " + id);
		}, function (error) {
			state.modalBusy = false;
			state.returnFocus = null;
			openActionError(error, "remove", id);
		});
	}

	function openSuccessModal(result, fallbackId) {
		var resultId = result && result.id ? String(result.id) : String(fallbackId || "");
		var ip = result && result.ip ? String(result.ip) : "—";
		var accessToken = result && typeof result.token === "string" ? result.token : "";
		var restarted = result ? result.restarted !== false : true;
		var hasPairClaim = result ? result.has_pair_claim !== false : true;

		var body = [];
		body.push(textWithStrong("设备 ", resultId, hasPairClaim
			? " 已通过审批，可以开始连接。设备会在下一次轮询时自动取得令牌。"
			: " 已通过审批，但该设备未提交一次性配对码，无法自动领取令牌，请手动复制下方令牌填入客户端。"));

		var detail = node("div", "wv-modal-detail");
		detail.appendChild(detailRow("设备 ID", resultId, true));
		detail.appendChild(detailRow("虚拟地址", ip, true));
		detail.appendChild(node("div", "wv-modal-token-label", "访问令牌"));
		var tokenRow = node("div", "wv-modal-token");
		tokenRow.appendChild(node("code", "wv-modal-code", accessToken || "服务器未返回令牌"));
		if (accessToken) {
			var tokenCopyButton = node("button", "wv-icon-btn");
			tokenCopyButton.type = "button";
			tokenCopyButton.setAttribute("aria-label", "复制访问令牌");
			tokenCopyButton.setAttribute("title", "复制访问令牌");
			tokenCopyButton.appendChild(icon("copy"));
			tokenCopyButton.addEventListener("click", function () {
				copyToken(accessToken);
			});
			tokenRow.appendChild(tokenCopyButton);
		}
		detail.appendChild(tokenRow);
		body.push(detail);
		body.push(modalNote("令牌等同于设备凭据，请只通过可信渠道交给对应设备。关闭后仍可在“已配对设备”中重新显示。", false));
		if (!restarted) {
			body.push(modalNote("网关服务重启失败，设备可能暂时无法连接。请在 OpenWrt 上检查 wvtun 服务后再试。", true));
		}

		var actions = [];
		if (accessToken) {
			actions.push({
				label: "复制令牌",
				variant: "wv-btn-ghost",
				icon: "copy",
				onClick: function () {
					copyToken(accessToken);
				}
			});
		}
		actions.push({
			label: "完成",
			variant: "wv-btn-primary",
			icon: "check-circle",
			autofocus: true,
			onClick: function () {
				closeModal(true);
			}
		});

		openModal({
			title: "设备已批准",
			icon: "check-circle",
			tone: "success",
			body: body,
			actions: actions
		});
	}

	function openActionError(error, kind, id) {
		var message = error && error.message ? error.message : "操作没有完成，请稍后重试。";
		var isTokenError = error && (error.status === 403 || error.status === 401 || error.code === "invalid_token");
		if (isTokenError) {
			message = "页面凭据已失效，请刷新整个页面后重试。";
		}
		var retryable = error && (error.code === "network" || error.code === "timeout" || (error.status && error.status >= 500));
		var title = kind === "approve" ? "批准没有完成" : (kind === "reapprove" ? "重新批准没有完成" : (kind === "remove" ? "删除没有完成" : "拒绝没有完成"));
		var body = [node("p", "wv-modal-text", message)];
		if (id) {
			var detail = node("div", "wv-modal-detail");
			detail.appendChild(detailRow("设备 ID", id, true));
			body.push(detail);
		}
		if (error && error.code === "not_pending") {
			body.push(modalNote("该设备可能已被其他管理员处理。关闭弹窗后会重新读取待审批列表。", false));
		}
		if (error && error.code === "not_found") {
			body.push(modalNote("该设备可能已被其他管理员删除。关闭弹窗后会重新读取设备列表。", false));
		}

		var actions = [
			{
				label: "关闭",
				variant: "wv-btn-ghost",
				autofocus: true,
				onClick: function () {
					closeModal(!isTokenError);
				}
			}
		];
		if (retryable && id) {
			actions.push({
				label: "重试",
				variant: "wv-btn-primary",
				icon: "refresh",
				onClick: function (button) {
					if (kind === "approve") {
						var pendingEntry = (state.data && Array.isArray(state.data.pending)) ? state.data.pending.filter(function (item) { return String(item.id || "") === String(id); })[0] : null;
						doApprove(id, button, pendingEntry && pendingEntry.pair_hint ? String(pendingEntry.pair_hint) : "");
					} else if (kind === "reapprove") {
						doReapprove(id, button);
					} else if (kind === "remove") {
						doRemove(id, button);
					} else {
						doReject(id, button);
					}
				}
			});
		}

		openModal({
			title: title,
			icon: "alert",
			tone: "danger",
			body: body,
			actions: actions
		});
	}

	/* ---------------- 隧道策略 ---------------- */

	function policyFormValues() {
		return {
			routes: el.policyRoutes ? el.policyRoutes.value : "",
			dns: el.policyDns ? el.policyDns.value : "",
			mtu: el.policyMtu ? el.policyMtu.value : ""
		};
	}

	// 没有已保存策略时给出建议 MTU，不生成任何默认路由。
	function policySnapshotFrom(policy) {
		return {
			routes: policy && Array.isArray(policy.routes) ? policy.routes.join("\n") : "",
			dns: policy && Array.isArray(policy.dns) ? policy.dns.join("\n") : "",
			mtu: policy && policy.mtu !== null && policy.mtu !== undefined ? String(policy.mtu) : "1400"
		};
	}

	function fillPolicyForm(policy) {
		if (!el.policyForm) return;
		var snapshot = policySnapshotFrom(policy);
		if (el.policyRoutes) el.policyRoutes.value = snapshot.routes;
		if (el.policyDns) el.policyDns.value = snapshot.dns;
		if (el.policyMtu) el.policyMtu.value = snapshot.mtu;
	}

	function isPolicyDirty() {
		var values = policyFormValues();
		var snapshot = state.policy.snapshot;
		return values.routes !== snapshot.routes || values.dns !== snapshot.dns || values.mtu !== snapshot.mtu;
	}

	function setPolicyStatus(text, tone) {
		if (!el.policyStatus) return;
		el.policyStatus.textContent = text || "";
		el.policyStatus.classList.toggle("is-error", tone === "error");
		el.policyStatus.classList.toggle("is-success", tone === "success");
	}

	function renderPolicyMeta(policy) {
		var configured = !!(policy && Array.isArray(policy.routes) && policy.routes.length);
		var version = policy && typeof policy.version === "number" ? policy.version : null;
		if (el.policyVersion) {
			el.policyVersion.textContent = version !== null ? "v" + version : "未配置";
			el.policyVersion.setAttribute("aria-label", version !== null ? "策略版本 " + version : "尚未配置策略");
		}
		setText(el.statPolicyVersion, version !== null ? "v" + version : "未配置");
		if (el.policyEmpty) el.policyEmpty.hidden = configured;
	}

	function renderPolicyStatus() {
		var ps = state.policy;
		var text = "";
		var tone = "";
		if (!ps.loaded) {
			if (ps.loadFailed) {
				text = "无法读取当前策略，请检查网络或登录状态后刷新页面";
				tone = "error";
			} else {
				text = "正在读取当前策略…";
			}
		} else if (ps.saving) {
			text = "正在保存策略并重启网关…";
		} else if (ps.error) {
			text = "保存失败：" + ps.error;
			tone = "error";
		} else if (ps.dirty) {
			text = "有未保存的修改";
		} else if (ps.savedVersion !== null) {
			text = "已保存为 v" + ps.savedVersion + "，客户端重新连接时生效";
			tone = "success";
		} else if (ps.policy && Array.isArray(ps.policy.routes) && ps.policy.routes.length) {
			text = "当前版本 v" + (ps.policy.version !== null ? ps.policy.version : "?") + "，保存后客户端重新连接时生效";
		} else {
			text = "尚未配置策略：请至少填写一条路由网段后保存";
		}
		setPolicyStatus(text, tone);
	}

	function updatePolicyControls() {
		var ps = state.policy;
		var locked = ps.saving;
		if (el.policyForm) el.policyForm.setAttribute("aria-busy", locked ? "true" : "false");
		if (el.policyRoutes) el.policyRoutes.disabled = locked;
		if (el.policyDns) el.policyDns.disabled = locked;
		if (el.policyMtu) el.policyMtu.disabled = locked;
		if (el.policySave) {
			el.policySave.disabled = locked || !ps.loaded;
			var label = el.policySave.querySelector("span");
			if (label) label.textContent = locked ? "正在保存…" : "保存策略";
		}
		if (el.policyReset) el.policyReset.disabled = locked || !ps.loaded || !ps.dirty;
	}

	function applyPolicyFromServer(serverPolicy) {
		var ps = state.policy;
		renderPolicyMeta(serverPolicy);
		ps.policy = serverPolicy;
		ps.loaded = true;
		ps.loadFailed = false;
		// 保存中、正在编辑或聚焦时保留用户输入，只更新只读信息，避免自动刷新覆盖编辑内容。
		if (ps.saving || ps.dirty || ps.focused) {
			renderPolicyStatus();
			updatePolicyControls();
			return;
		}
		fillPolicyForm(serverPolicy);
		ps.snapshot = policyFormValues();
		ps.dirty = false;
		renderPolicyStatus();
		updatePolicyControls();
	}

	function onPolicyInput() {
		var ps = state.policy;
		ps.dirty = isPolicyDirty();
		ps.error = "";
		ps.savedVersion = null;
		renderPolicyStatus();
		updatePolicyControls();
	}

	function restorePolicyFocus() {
		var ps = state.policy;
		if (!ps.refocus) return;
		ps.refocus = false;
		if (el.policySave && typeof el.policySave.focus === "function") {
			try {
				el.policySave.focus({ preventScroll: true });
			} catch (focusError) {
				el.policySave.focus();
			}
		}
	}

	function policySaveFailed(message, code, status) {
		var ps = state.policy;
		if (status === 401 || status === 403 || code === "invalid_token") {
			message = "页面凭据已失效，请刷新整个页面后重试。";
		}
		ps.saving = false;
		ps.error = message;
		renderPolicyStatus();
		updatePolicyControls();
		restorePolicyFocus();
		showToast("策略保存失败", true);
		announce("策略保存失败");
	}

	function applySavedPolicy(result) {
		var ps = state.policy;
		var saved = normalizePolicy(result && result.policy);
		ps.saving = false;
		ps.error = "";
		if (saved) {
			ps.policy = saved;
			ps.savedVersion = saved.version;
			if (state.data) state.data.policy = saved;
			fillPolicyForm(saved);
			ps.snapshot = policyFormValues();
			ps.dirty = false;
			renderPolicyMeta(saved);
		} else {
			ps.snapshot = policyFormValues();
			ps.dirty = false;
			ps.savedVersion = null;
		}
		renderPolicyStatus();
		updatePolicyControls();
		restorePolicyFocus();
		showToast("策略已保存，客户端重新连接时生效", false);
		announce("隧道策略已保存，客户端重新连接时生效");
		if (state.loading) {
			state.reloadRequested = true;
		} else {
			load({ manual: false });
		}
	}

	function startPolicySave() {
		var ps = state.policy;
		if (ps.saving || !ps.loaded) return;
		if (!el.policyRoutes || !el.policyRoutes.value.trim()) {
			ps.dirty = isPolicyDirty();
			ps.error = "请至少填写一条路由网段";
			renderPolicyStatus();
			updatePolicyControls();
			el.policyRoutes.focus();
			return;
		}
		ps.error = "";
		ps.dirty = isPolicyDirty();
		ps.refocus = !!(el.policyForm && el.policyForm.contains(document.activeElement));
		ps.saving = true;
		updatePolicyControls();
		renderPolicyStatus();

		var params = new URLSearchParams();
		params.set("token", token);
		params.set("routes", el.policyRoutes ? el.policyRoutes.value : "");
		params.set("dns", el.policyDns ? el.policyDns.value : "");
		params.set("mtu", el.policyMtu ? String(el.policyMtu.value).trim() : "");

		requestJson(policyUrl, {
			method: "POST",
			credentials: "same-origin",
			cache: "no-store",
			headers: {
				"Accept": "application/json",
				"Content-Type": "application/x-www-form-urlencoded; charset=UTF-8"
			},
			body: params.toString()
		}, 30000).then(function (result) {
			if (!result || result.ok === false) {
				policySaveFailed(
					result && result.message ? result.message : "服务器拒绝了请求",
					result && result.error,
					0
				);
				return;
			}
			applySavedPolicy(result);
		}, function (error) {
			policySaveFailed(
				error && error.message ? error.message : "保存没有完成，请稍后重试",
				error && error.code,
				error && error.status
			);
		});
	}

	function resetPolicyForm() {
		var ps = state.policy;
		if (ps.saving || !ps.loaded) return;
		fillPolicyForm(ps.policy);
		ps.snapshot = policyFormValues();
		ps.dirty = false;
		ps.error = "";
		ps.savedVersion = null;
		renderPolicyStatus();
		updatePolicyControls();
		showToast("已放弃未保存的修改", false);
	}

	function initPolicyForm() {
		if (!el.policyForm) return;
		el.policyForm.addEventListener("submit", function (event) {
			event.preventDefault();
			startPolicySave();
		});
		el.policyForm.addEventListener("input", onPolicyInput);
		el.policyForm.addEventListener("change", onPolicyInput);
		el.policyForm.addEventListener("focusin", function () {
			state.policy.focused = true;
		});
		el.policyForm.addEventListener("focusout", function () {
			// 延后判断焦点去向，避免焦点移到保存按钮的瞬间误判并重绘表单。
			setTimeout(function () {
				state.policy.focused = !!(el.policyForm && el.policyForm.contains(document.activeElement));
			}, 0);
		});
		if (el.policyReset) el.policyReset.addEventListener("click", resetPolicyForm);
		// 数据尚未加载时保持占位（版本“—”且不显示空状态），避免把“读取失败”误报为“未配置策略”。
		renderPolicyStatus();
		updatePolicyControls();
	}

	/* ---------------- 事件与初始化 ---------------- */

	function onModalKeydown(event) {
		if (!state.modalOpen) return;
		if (event.key === "Escape") {
			event.preventDefault();
			if (!state.modalBusy) closeModal(true);
			return;
		}
		if (event.key !== "Tab") return;
		var focusable = getModalFocusable();
		if (!focusable.length) {
			event.preventDefault();
			return;
		}
		var first = focusable[0];
		var last = focusable[focusable.length - 1];
		var active = document.activeElement;
		if (event.shiftKey) {
			if (active === first || !el.modal.contains(active)) {
				event.preventDefault();
				last.focus();
			}
		} else if (active === last || !el.modal.contains(active)) {
			event.preventDefault();
			first.focus();
		}
	}

	function init() {
		initPolicyForm();
		if (el.refresh) el.refresh.addEventListener("click", manualRefresh);
		if (el.errorRetry) el.errorRetry.addEventListener("click", manualRefresh);
		if (el.modalBackdrop) {
			el.modalBackdrop.addEventListener("click", function () {
				if (!state.modalBusy) closeModal(true);
			});
		}
		document.addEventListener("keydown", onModalKeydown);
		document.addEventListener("visibilitychange", function () {
			if (document.hidden) {
				if (state.timer) {
					clearTimeout(state.timer);
					state.timer = null;
				}
				return;
			}
			if (!state.modalOpen && !state.loading) {
				load({ manual: false });
			}
		});
		window.addEventListener("online", function () {
			if (!state.modalOpen && !state.loading) load({ manual: false });
		});
		if (el.gwDot) el.gwDot.className = "wv-dot is-muted";
		setText(el.gwPillText, "正在读取网关状态…");
		setLastUpdated();
		load({ manual: false });
	}

	init();
})();
