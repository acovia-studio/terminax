(function () {
	"use strict";

	var STORAGE_KEY = "terminax-lang";
	var root = document.documentElement;

	var strings = {
		"ui.skip_to_content": { en: "Skip to content", "zh-CN": "跳到主要内容", "zh-TW": "跳到主要內容" },
		"ui.language": { en: "Language", "zh-CN": "语言", "zh-TW": "語言" },
		"ui.theme": { en: "Theme", "zh-CN": "主题", "zh-TW": "主題" },
		"ui.instances": { en: "Instances", "zh-CN": "实例", "zh-TW": "實例" },
		"ui.new_instance": { en: "New instance", "zh-CN": "新建实例", "zh-TW": "新建實例" },
		"ui.loading": { en: "Loading…", "zh-CN": "加载中…", "zh-TW": "載入中…" },
		"ui.close": { en: "Close", "zh-CN": "关闭", "zh-TW": "關閉" },
		"ui.name": { en: "Name", "zh-CN": "名称", "zh-TW": "名稱" },
		"ui.working_dir": { en: "Working directory", "zh-CN": "工作目录", "zh-TW": "工作目錄" },
		"ui.working_dir_hint": {
			en: "Leave blank to use the home directory; ~ is also expanded.",
			"zh-CN": "留空则使用家目录；也可以写 ~。",
			"zh-TW": "留空則使用家目錄；也可以寫 ~。"
		},
		"ui.start_command": { en: "Start command", "zh-CN": "启动命令", "zh-TW": "啟動指令" },
		"ui.start_command_hint": {
			en: "Runs directly without a shell; quote arguments with spaces. Set the working directory instead of using cd.",
			"zh-CN": "直接执行，不经过 shell；含空格的参数请加引号；切换目录请使用工作目录字段。",
			"zh-TW": "直接執行，不經過 shell；含空格的參數請加引號；切換目錄請使用工作目錄欄位。"
		},
		"ui.stop_command": { en: "Stop command", "zh-CN": "停止命令", "zh-TW": "停止指令" },
		"ui.stop_command_hint": {
			en: "Written to the process stdin. If it does not exit within 10 seconds the process tree is killed.",
			"zh-CN": "停止时写入进程标准输入；10 秒内未退出会强制结束整个进程树。",
			"zh-TW": "停止時寫入行程標準輸入；10 秒內未結束會強制結束整個行程樹。"
		},
		"ui.optional": { en: "optional", "zh-CN": "可选", "zh-TW": "選填" },
		"ui.cancel": { en: "Cancel", "zh-CN": "取消", "zh-TW": "取消" },
		"ui.save": { en: "Save", "zh-CN": "保存", "zh-TW": "儲存" },
		"ui.delete_instance": { en: "Delete instance", "zh-CN": "删除实例", "zh-TW": "刪除實例" },
		"ui.delete_confirm": { en: "Delete this instance?", "zh-CN": "删除这个实例？", "zh-TW": "刪除這個實例？" },
		"ui.delete_warning": {
			en: "This removes the instance from terminax. Its process and files are not deleted.",
			"zh-CN": "只会从 terminax 删除这个实例，不会删除进程或文件。",
			"zh-TW": "只會從 terminax 刪除這個實例，不會刪除行程或檔案。"
		},
		"ui.instances_lead": {
			en: "Each instance is a start command, a stop command, and a live console.",
			"zh-CN": "每个实例就是一个启动命令、一个停止命令和一条实时控制台。",
			"zh-TW": "每個實例就是一個啟動指令、一個停止指令和一條即時控制台。"
		},
		"ui.no_instances": { en: "No instances yet", "zh-CN": "还没有实例", "zh-TW": "還沒有實例" },
		"ui.no_instances_lead": {
			en: "Create one with a start command; the console follows its output.",
			"zh-CN": "填好启动命令创建一个，控制台会实时跟随输出。",
			"zh-TW": "填好啟動指令建立一個，主控台會即時跟隨輸出。"
		},
		"ui.start": { en: "Start", "zh-CN": "启动", "zh-TW": "啟動" },
		"ui.stop": { en: "Stop", "zh-CN": "停止", "zh-TW": "停止" },
		"ui.edit": { en: "Edit", "zh-CN": "编辑", "zh-TW": "編輯" },
		"ui.delete": { en: "Delete", "zh-CN": "删除", "zh-TW": "刪除" },
		"ui.console": { en: "Console", "zh-CN": "控制台", "zh-TW": "控制台" },
		"ui.commands": { en: "Commands", "zh-CN": "命令", "zh-TW": "指令" },
		"ui.files": { en: "Files", "zh-CN": "文件", "zh-TW": "檔案" },
		"ui.more": { en: "More", "zh-CN": "更多", "zh-TW": "更多" },
		"ui.file_select": { en: "Select", "zh-CN": "选择", "zh-TW": "選擇" },
		"ui.file_selected_count": { en: "{n} selected", "zh-CN": "已选择 {n} 项", "zh-TW": "已選擇 {n} 項" },
		"ui.file_new": { en: "New file", "zh-CN": "新建文件", "zh-TW": "新增檔案" },
		"ui.file_new_dir": { en: "New folder", "zh-CN": "新建文件夹", "zh-TW": "新增資料夾" },
		"ui.file_refresh": { en: "Refresh", "zh-CN": "刷新", "zh-TW": "重新整理" },
		"ui.file_parent": { en: "Parent", "zh-CN": "上级", "zh-TW": "上層" },
		"ui.file_empty": {
			en: "This folder is empty.",
			"zh-CN": "这个文件夹是空的。",
			"zh-TW": "這個資料夾是空的。"
		},
		"ui.file_name": { en: "Name", "zh-CN": "名称", "zh-TW": "名稱" },
		"ui.file_entry_required": {
			en: "Please enter a name or destination.",
			"zh-CN": "请填写名称或目标路径。",
			"zh-TW": "請填寫名稱或目標路徑。"
		},
		"ui.file_create": { en: "Create", "zh-CN": "创建", "zh-TW": "建立" },
		"ui.file_rename": { en: "Rename", "zh-CN": "重命名", "zh-TW": "重新命名" },
		"ui.file_rename_title": { en: "Rename item", "zh-CN": "重命名项目", "zh-TW": "重新命名項目" },
		"ui.file_delete_title": { en: "Delete item", "zh-CN": "删除项目", "zh-TW": "刪除項目" },
		"ui.file_delete_confirm": {
			en: "Delete this item?",
			"zh-CN": "删除这个项目？",
			"zh-TW": "刪除這個項目？"
		},
		"ui.file_delete_warning": {
			en: "Directories are deleted with everything inside.",
			"zh-CN": "文件夹会被连同内容一起删除。",
			"zh-TW": "資料夾會連同內容一併刪除。"
		},
		"ui.file_editor_title": { en: "Edit file", "zh-CN": "编辑文件", "zh-TW": "編輯檔案" },
		"ui.details": { en: "Details", "zh-CN": "详情", "zh-TW": "詳細資訊" },
		"ui.download": { en: "Download", "zh-CN": "下载", "zh-TW": "下載" },
		"ui.copy": { en: "Copy", "zh-CN": "复制", "zh-TW": "複製" },
		"ui.move": { en: "Move", "zh-CN": "移动", "zh-TW": "移動" },
		"ui.file_permissions": { en: "Change permissions", "zh-CN": "更改权限位", "zh-TW": "變更權限位" },
		"ui.file_permissions_name": { en: "Permissions", "zh-CN": "权限", "zh-TW": "權限" },
		"ui.file_mode": { en: "Mode", "zh-CN": "权限位", "zh-TW": "權限位" },
		"ui.file_mode_hint": {
			en: "Octal mode, for example 644 or 755.",
			"zh-CN": "八进制权限，例如 644 或 755。",
			"zh-TW": "八進位權限，例如 644 或 755。"
		},
		"ui.file_destination": { en: "Destination", "zh-CN": "目标路径", "zh-TW": "目標路徑" },
		"ui.file_destination_folder": { en: "Destination folder", "zh-CN": "目标文件夹", "zh-TW": "目標資料夾" },
		"ui.file_destination_hint": {
			en: "Relative to this folder; / for the workspace root",
			"zh-CN": "相对当前目录；/ 表示工作区根目录",
			"zh-TW": "相對目前目錄；/ 表示工作區根目錄"
		},
		"ui.file_copy_selected_title": { en: "Copy items", "zh-CN": "复制项目", "zh-TW": "複製項目" },
		"ui.file_move_selected_title": { en: "Move items", "zh-CN": "移动项目", "zh-TW": "移動項目" },
		"ui.file_delete_selected_title": { en: "Delete items", "zh-CN": "删除项目", "zh-TW": "刪除項目" },
		"ui.file_copy_title": { en: "Copy item", "zh-CN": "复制项目", "zh-TW": "複製項目" },
		"ui.file_move_title": { en: "Move item", "zh-CN": "移动项目", "zh-TW": "移動項目" },
		"ui.file_type": { en: "Type", "zh-CN": "类型", "zh-TW": "類型" },
		"ui.file_size": { en: "Size", "zh-CN": "大小", "zh-TW": "大小" },
		"ui.file_modified": { en: "Modified", "zh-CN": "修改时间", "zh-TW": "修改時間" },
		"ui.file_path": { en: "Path", "zh-CN": "路径", "zh-TW": "路徑" },
		"ui.file_kind_dir": { en: "Folder", "zh-CN": "文件夹", "zh-TW": "資料夾" },
		"ui.file_kind_file": { en: "File", "zh-CN": "文件", "zh-TW": "檔案" },
		"ui.file_copied": { en: "Copied", "zh-CN": "已复制", "zh-TW": "已複製" },
		"ui.file_moved": { en: "Moved", "zh-CN": "已移动", "zh-TW": "已移動" },
		"ui.file_permissions_changed": {
			en: "Permissions changed",
			"zh-CN": "权限已更改",
			"zh-TW": "權限已變更"
		},
		"ui.file_saved": { en: "File saved", "zh-CN": "文件已保存", "zh-TW": "檔案已儲存" },
		"ui.file_created": { en: "Created", "zh-CN": "已创建", "zh-TW": "已建立" },
		"ui.file_renamed": { en: "Renamed", "zh-CN": "已重命名", "zh-TW": "已重新命名" },
		"ui.file_deleted": { en: "Deleted", "zh-CN": "已删除", "zh-TW": "已刪除" },
		"ui.file_binary": {
			en: "Binary files cannot be opened in the editor.",
			"zh-CN": "二进制文件不能打开编辑。",
			"zh-TW": "二進位檔案不能開啟編輯。"
		},
		"ui.file_too_large": {
			en: "File is larger than 2 MiB.",
			"zh-CN": "文件超过 2 MiB，无法打开。",
			"zh-TW": "檔案超過 2 MiB，無法開啟。"
		},
		"ui.file_permission_denied": {
			en: "Permission denied: the file is read-only or locked.",
			"zh-CN": "权限被拒绝：文件是只读的或正被占用。",
			"zh-TW": "權限被拒絕：檔案是唯讀的或正被佔用。"
		},
		"ui.run": { en: "Run", "zh-CN": "运行", "zh-TW": "執行" },
		"ui.clear": { en: "Clear", "zh-CN": "清空", "zh-TW": "清除" },
		"ui.send": { en: "Send", "zh-CN": "发送", "zh-TW": "送出" },
		"ui.command_runner_placeholder": {
			en: "Enter a command",
			"zh-CN": "输入命令",
			"zh-TW": "輸入指令"
		},
		"ui.command_stdin_placeholder": {
			en: "Send a line to the running command",
			"zh-CN": "向运行中的命令发送一行输入",
			"zh-TW": "向執行中的指令傳送一行輸入"
		},
		"ui.command_empty": {
			en: "No commands yet.",
			"zh-CN": "还没有执行过命令。",
			"zh-TW": "還沒有執行過指令。"
		},
		"ui.empty_console": { en: "No output yet.", "zh-CN": "还没有输出。", "zh-TW": "還沒有輸出。" },
		"ui.running": { en: "Running", "zh-CN": "运行中", "zh-TW": "執行中" },
		"ui.stopped": { en: "Stopped", "zh-CN": "已停止", "zh-TW": "已停止" },
		"ui.stopping": { en: "Stopping", "zh-CN": "停止中", "zh-TW": "停止中" },
		"ui.pid": { en: "pid", "zh-CN": "进程号", "zh-TW": "行程號" },
		"ui.uptime": { en: "up", "zh-CN": "已运行", "zh-TW": "已執行" },
		"ui.waiting_for_exit": {
			en: "Waiting for the process to exit",
			"zh-CN": "正在等待进程退出",
			"zh-TW": "正在等待行程結束"
		},
		"ui.live": { en: "Live", "zh-CN": "实时", "zh-TW": "即時" },
		"ui.offline": { en: "offline", "zh-CN": "离线", "zh-TW": "離線" },
		"ui.connecting": { en: "Connecting", "zh-CN": "连接中", "zh-TW": "連線中" },
		"ui.instance_created": { en: "Instance created", "zh-CN": "实例已创建", "zh-TW": "實例已建立" },
		"ui.instance_updated": { en: "Instance updated", "zh-CN": "实例已更新", "zh-TW": "實例已更新" },
		"ui.instance_deleted": { en: "Instance deleted", "zh-CN": "实例已删除", "zh-TW": "實例已刪除" },
		"ui.instance_started": { en: "Started", "zh-CN": "已启动", "zh-TW": "已啟動" },
		"ui.stop_requested": { en: "Stop requested", "zh-CN": "已请求停止", "zh-TW": "已請求停止" },
		"ui.stop_first": { en: "Stop the instance first", "zh-CN": "请先停止实例", "zh-TW": "請先停止實例" },
		"ui.not_found": { en: "Instance not found", "zh-CN": "实例不存在", "zh-TW": "實例不存在" },
		"ui.edit_instance": { en: "Edit instance", "zh-CN": "编辑实例", "zh-TW": "編輯實例" },
		"ui.retry": { en: "Retry", "zh-CN": "重试", "zh-TW": "重試" },
		"ui.load_failed": { en: "Could not reach the panel", "zh-CN": "连接不到面板", "zh-TW": "連線不到面板" },
		"ui.sidebar_empty": { en: "No instances", "zh-CN": "暂无实例", "zh-TW": "暫無實例" },
		"ui.login_title": { en: "Sign in", "zh-CN": "登录", "zh-TW": "登入" },
		"ui.login_lead": {
			en: "Sign in to manage this server's processes.",
			"zh-CN": "登录后管理这台服务器上的进程。",
			"zh-TW": "登入後管理這台伺服器上的行程。"
		},
		"ui.username": { en: "Username", "zh-CN": "用户名", "zh-TW": "使用者名稱" },
		"ui.password": { en: "Password", "zh-CN": "密码", "zh-TW": "密碼" },
		"ui.show_password": { en: "Show password", "zh-CN": "显示密码", "zh-TW": "顯示密碼" },
		"ui.hide_password": { en: "Hide password", "zh-CN": "隐藏密码", "zh-TW": "隱藏密碼" },
		"ui.login": { en: "Sign in", "zh-CN": "登录", "zh-TW": "登入" },
		"ui.signing_in": { en: "Signing in…", "zh-CN": "登录中…", "zh-TW": "登入中…" },
		"ui.logout": { en: "Log out", "zh-CN": "退出登录", "zh-TW": "登出" },
		"ui.logout_confirm": {
			en: "Log out of this panel?",
			"zh-CN": "确定退出登录吗？",
			"zh-TW": "確定要登出嗎？"
		},
		"ui.login_failed": {
			en: "Incorrect username or password.",
			"zh-CN": "用户名或密码错误。",
			"zh-TW": "使用者名稱或密碼錯誤。"
		},
		"ui.login_rate_limited": {
			en: "Too many attempts. Try again in a few minutes.",
			"zh-CN": "尝试次数过多，请几分钟后再试。",
			"zh-TW": "嘗試次數過多，請幾分鐘後再試。"
		}
	};

	function normalize(value) {
		if (value === "zh" || value === "zh-CN") {
			return "zh-CN";
		}
		if (value === "zh-TW") {
			return "zh-TW";
		}
		return "en";
	}

	var lang = "en";
	try {
		var stored = localStorage.getItem(STORAGE_KEY);
		if (stored) {
			lang = normalize(stored);
		}
	} catch (error) {
		/* ignore */
	}

	function conv(key) {
		var entry = strings[key];
		if (!entry) {
			return key;
		}
		return entry[lang] || entry.en || key;
	}

	function applyStatic(node) {
		var scope = node || document;
		scope.querySelectorAll("[data-i18n]").forEach(function (element) {
			element.textContent = conv(element.getAttribute("data-i18n"));
		});
		scope.querySelectorAll("[data-i18n-title]").forEach(function (element) {
			element.setAttribute("title", conv(element.getAttribute("data-i18n-title")));
		});
		scope.querySelectorAll("[data-i18n-aria-label]").forEach(function (element) {
			element.setAttribute("aria-label", conv(element.getAttribute("data-i18n-aria-label")));
		});
	}

	function setLang(value) {
		lang = normalize(value);
		root.lang = lang;
		try {
			localStorage.setItem(STORAGE_KEY, lang);
		} catch (error) {
			/* ignore */
		}
		applyStatic(document);
	}

	function applyAll() {
		applyStatic(document);
		root.classList.add("i18n-ready");
	}

	root.lang = lang;
	window.terminaxI18n = {
		get lang() {
			return lang;
		},
		conv: conv,
		setLang: setLang
	};
	if (document.readyState === "loading") {
		applyAll();
		document.addEventListener("DOMContentLoaded", applyAll);
	} else {
		applyAll();
	}
})();
