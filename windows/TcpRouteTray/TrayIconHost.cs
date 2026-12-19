using System.Drawing;
using Forms = System.Windows.Forms;

namespace TcpRouteTray;

internal sealed class TrayIconHost : IDisposable
{
    private readonly TcpRouteController _controller;
    private readonly LogWindow _window;
    private readonly System.Windows.Application _application;
    private readonly Forms.NotifyIcon _icon;
    private readonly Icon _trayIcon;
    private readonly Forms.ContextMenuStrip _menu = new();
    private bool _busy;

    public TrayIconHost(TcpRouteController controller, LogWindow window, System.Windows.Application application)
    {
        _controller = controller; _window = window; _application = application;
        _menu.Opening += (_, _) => RebuildMenu();
        _trayIcon = LoadIcon();
        _icon = new Forms.NotifyIcon { ContextMenuStrip = _menu, Icon = _trayIcon, Text = "TcpRoute2", Visible = true };
        _icon.MouseClick += (_, args) => { if (args.Button == Forms.MouseButtons.Left) _window.ShowOutput(); };
        RebuildMenu();
    }

    public Task StartAsync() => RunAsync(() => _controller.StartAsync());

    private void RebuildMenu()
    {
        _menu.Items.Clear();
        var running = _controller.IsRunning;
        var mode = _controller.UseWintun ? "TUN / VPN (Wintun)" : T("Proxy", "代理", "代理");
        _icon.Text = "TcpRoute2 - " + (running ? mode : T("Stopped", "已停止", "已停止"));
        _menu.Items.Add(new Forms.ToolStripMenuItem(running ? $"{mode} · 127.0.0.1:{_controller.RunningPort}" : T("Stopped", "已停止", "已停止")) { Enabled = false });
        _menu.Items.Add(new Forms.ToolStripMenuItem(_controller.LastMessage) { Enabled = false });
        var copyProxy = Submenu(T("Copy proxy", "复制代理", "複製代理"));
        foreach (var format in new[] {
            (Id: "url", Label: T("Proxy URL", "代理地址", "代理位址")),
            (Id: "cmd", Label: T("CMD environment variables", "CMD 环境变量", "CMD 環境變數")),
            (Id: "ps", Label: T("PowerShell environment variables", "PowerShell 环境变量", "PowerShell 環境變數"))
        })
            Add(copyProxy.DropDownItems, format.Label, () => {
                var port = _controller.LocalProxyPort;
                var endpoint = $"http://127.0.0.1:{port}";
                var text = format.Id == "url" ? endpoint : string.Join("\r\n", new[] {
                    (Name: "HTTP_PROXY", Value: endpoint),
                    (Name: "HTTPS_PROXY", Value: endpoint),
                    (Name: "ALL_PROXY", Value: $"socks5h://127.0.0.1:{port}")
                }.Select(variable => format.Id == "cmd"
                    ? $"set \"{variable.Name}={variable.Value}\""
                    : $"$env:{variable.Name} = '{variable.Value}'"));
                Forms.Clipboard.SetText(text);
                _controller.RecordEvent(T($"Copied {format.Label}", $"已复制{format.Label}", $"已複製{format.Label}"));
                return Task.CompletedTask;
            });
        Add(_menu.Items, T("Activity log", "活动日志", "活動日誌"), () => { _window.ShowOutput(); return Task.CompletedTask; });
        _menu.Items.Add(new Forms.ToolStripSeparator());
        Add(_menu.Items, running ? T("Stop", "停止", "停止") : T("Start", "启动", "啟動"), async () => {
            if (_controller.IsRunning) await _controller.StopAsync(); else await _controller.StartAsync();
        });
        Add(_menu.Items, T("Restart", "重新启动", "重新啟動"), () => _controller.RestartAsync(), running);
        Add(_menu.Items, T("Connectivity check", "连通性检查", "連通性檢查"), async () => {
            var elapsed = await _controller.MeasureSocksConnectAsync(); _controller.RecordEvent($"SOCKS5 connect: {elapsed} ms");
        }, running);
        var network = Submenu(T("Network mode", "网络模式", "網路模式"));
        Choice(network, T("Proxy", "代理", "代理"), !_controller.UseWintun, () => _controller.SetUseWintun(false), !running);
        Choice(network, "TUN / VPN (Wintun)", _controller.UseWintun, () => _controller.SetUseWintun(true), !running);
        var interfaces = Submenu(T("Outbound interface", "出口网络接口", "出口網路介面"));
        Choice(interfaces, T("Automatic", "自动", "自動"), _controller.OutboundInterfaceId == "", () => _controller.SetOutboundInterface(""), !running);
        foreach (var adapter in WintunNetwork.AvailableInterfaces())
            Choice(interfaces, adapter.Name, adapter.Id == _controller.OutboundInterfaceId, () => _controller.SetOutboundInterface(adapter.Id), !running).ToolTipText = adapter.Id;
        if (_controller.OutboundInterfaceId != "" && !interfaces.DropDownItems.OfType<Forms.ToolStripMenuItem>().Any(item => item.Checked))
            interfaces.DropDownItems.Add(new Forms.ToolStripMenuItem(T("Selected interface unavailable", "已选接口不可用", "已選介面不可用")) { Enabled = false });

        var preferences = Submenu(T("Runtime settings", "运行设置", "執行設定"));
        Choice(preferences, T("System proxy", "系统代理", "系統代理"), _controller.SystemProxyEnabled, () => _controller.SetSystemProxyEnabled(!_controller.SystemProxyEnabled), !_controller.UseWintun);
        Choice(preferences, T("Allow LAN", "允许 LAN", "允許 LAN"), _controller.AllowLan, () => _controller.SetAllowLan(!_controller.AllowLan), !running && !_controller.UseWintun);
        Choice(preferences, "STUN", _controller.AllowStun, () => _controller.SetAllowStun(!_controller.AllowStun), !running && !_controller.IsStarting);
        Choice(preferences, "QUIC", _controller.AllowQuic, () => _controller.SetAllowQuic(!_controller.AllowQuic), !running && !_controller.IsStarting);
        Choice(preferences, "IPv6", _controller.EnableIpv6, () => _controller.SetEnableIpv6(!_controller.EnableIpv6), !running && !_controller.IsStarting);
        var language = new Forms.ToolStripMenuItem(T("Language", "语言", "語言"));
        foreach (var option in new[] { (Id: "system", Label: T("System", "跟随系统", "跟隨系統")), (Id: "en", Label: "English"), (Id: "zh-Hans", Label: "简体中文"), (Id: "zh-Hant", Label: "繁體中文") })
            Choice(language, option.Label, _controller.Language == option.Id, () => _controller.SetLanguage(option.Id), true);
        preferences.DropDownItems.Add(language);
        var appearance = new Forms.ToolStripMenuItem(T("Appearance", "主题", "主題"));
        foreach (var option in new[] { (Id: "system", Label: T("System", "跟随系统", "跟隨系統")), (Id: "light", Label: T("Light", "浅色", "淺色")), (Id: "dark", Label: T("Dark", "深色", "深色")) })
            Choice(appearance, option.Label, _controller.Appearance == option.Id, () => _controller.SetAppearance(option.Id), true);
        preferences.DropDownItems.Add(appearance);

        Add(_menu.Items, T("Export activity log...", "导出活动日志…", "匯出活動日誌…"), () => { _controller.OpenLogs(); return Task.CompletedTask; });
        _menu.Items.Add(new Forms.ToolStripSeparator());
        Add(_menu.Items, T("Quit", "退出", "退出"), () => { _window.AllowClose(); _window.Close(); _application.Shutdown(); return Task.CompletedTask; });
    }

    private Forms.ToolStripMenuItem Submenu(string label)
    {
        var item = new Forms.ToolStripMenuItem(label); _menu.Items.Add(item); return item;
    }

    private Forms.ToolStripMenuItem Choice(Forms.ToolStripMenuItem parent, string label, bool selected, Action action, bool enabled)
    {
        var item = Add(parent.DropDownItems, label, () => { action(); return Task.CompletedTask; }, enabled);
        item.Checked = selected; return item;
    }

    private Forms.ToolStripMenuItem Add(Forms.ToolStripItemCollection items, string label, Func<Task> action, bool enabled = true)
    {
        var item = new Forms.ToolStripMenuItem(label);
        item.Enabled = enabled && !_busy && !_controller.IsStarting;
        item.Click += async (_, _) => await RunAsync(action);
        items.Add(item); return item;
    }

    private async Task RunAsync(Func<Task> action)
    {
        if (_busy) return;
        _busy = true;
        try { await action(); }
        catch (Exception error) { ReportError(error); }
        finally { _busy = false; RebuildMenu(); }
    }

    private void ReportError(Exception error)
    {
        _controller.RecordEvent(error.Message); _icon.BalloonTipTitle = "TcpRoute2"; _icon.BalloonTipText = error.Message;
        _icon.BalloonTipIcon = Forms.ToolTipIcon.Error; _icon.ShowBalloonTip(4000);
    }

    private string T(string english, string simplified, string traditional) => WindowsLocalization.T(_controller.Language, english, simplified, traditional);

    private static Icon LoadIcon()
    {
        var resource = System.Windows.Application.GetResourceStream(new Uri("pack://application:,,,/Assets/TcpRoute2.ico"));
        return resource is null ? (Icon)SystemIcons.Application.Clone() : new Icon(resource.Stream);
    }

    public void Dispose()
    {
        _window.AllowClose(); _window.Close();
        _icon.Visible = false; _icon.Dispose(); _trayIcon.Dispose(); _menu.Dispose();
    }
}
