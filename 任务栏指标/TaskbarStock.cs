using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Net;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using Microsoft.Win32;
using System.Windows.Forms;
using Timer = System.Windows.Forms.Timer;

namespace TaskbarStock
{
    internal class Quote
    {
        public string Code = "";
        public string Name = "";
        public double Price;
        // 接口原样返回的价格串：ETF/基金 3 位小数、股票/指数 2 位，按原始精度显示，
        // 不自己补零或截断（否则 1.496 会显示成 1.50）。
        public string PriceText = "";
        public double Pct;
        public bool Ok;
    }

    internal class Entry
    {
        public string Code = "";
        public string Name = "";
    }

    internal static class StockConfig
    {
        public static string FilePath()
        {
            return Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "stocks.txt");
        }

        public static List<Entry> Load()
        {
            string path = FilePath();
            if (!File.Exists(path)) Save(Defaults());

            List<Entry> list = new List<Entry>();
            foreach (string line in File.ReadAllLines(path, Encoding.UTF8))
            {
                string t = line.Trim();
                if (t.Length == 0 || t.StartsWith("#")) continue;
                string[] parts = t.Split(new char[] { ' ', '\t' }, 2);
                Entry e = new Entry();
                e.Code = parts[0].Trim().ToLower();
                e.Name = parts.Length > 1 ? parts[1].Trim() : "";
                if (e.Code.Length > 0) list.Add(e);
            }
            if (list.Count == 0) list = Defaults();
            return list;
        }

        public static void Save(List<Entry> list)
        {
            List<string> lines = new List<string>();
            foreach (Entry e in list)
                lines.Add(e.Code + (string.IsNullOrEmpty(e.Name) ? "" : " " + e.Name));
            File.WriteAllLines(FilePath(), lines, Encoding.UTF8);
        }

        public static List<Entry> Defaults()
        {
            List<Entry> d = new List<Entry>();
            d.Add(Make("sh600519", "贵州茅台"));
            d.Add(Make("sz300750", "宁德时代"));
            d.Add(Make("sh000001", "上证指数"));
            d.Add(Make("sz399006", "创业板指"));
            return d;
        }

        private static Entry Make(string code, string name)
        {
            Entry e = new Entry(); e.Code = code; e.Name = name; return e;
        }
    }

    internal static class AutoRun
    {
        private const string RunKey = @"Software\Microsoft\Windows\CurrentVersion\Run";
        private const string ValueName = "TaskbarStock";

        public static bool IsEnabled()
        {
            try
            {
                using (RegistryKey k = Registry.CurrentUser.OpenSubKey(RunKey))
                {
                    if (k == null) return false;
                    string v = k.GetValue(ValueName) as string;
                    if (string.IsNullOrEmpty(v)) return false;
                    return v.Trim('"').Equals(Application.ExecutablePath, StringComparison.OrdinalIgnoreCase);
                }
            }
            catch { return false; }
        }

        public static void Set(bool on)
        {
            using (RegistryKey k = Registry.CurrentUser.CreateSubKey(RunKey))
            {
                if (on) k.SetValue(ValueName, "\"" + Application.ExecutablePath + "\"");
                else k.DeleteValue(ValueName, false);
            }
        }
    }

    internal static class Api
    {
        public static string GetBody(string[] codes)
        {
            string url = "http://qt.gtimg.cn/q=" + string.Join(",", codes);
            HttpWebRequest req = (HttpWebRequest)WebRequest.Create(url);
            req.Timeout = 4000;
            req.ReadWriteTimeout = 4000;
            req.KeepAlive = false;
            req.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64)";
            using (HttpWebResponse resp = (HttpWebResponse)req.GetResponse())
            using (Stream s = resp.GetResponseStream())
            using (StreamReader rd = new StreamReader(s, Encoding.GetEncoding(936)))
                return rd.ReadToEnd();
        }

        public static Dictionary<string, Quote> Parse(string body)
        {
            Dictionary<string, Quote> map = new Dictionary<string, Quote>();
            if (string.IsNullOrEmpty(body)) return map;

            foreach (string raw in body.Split(new char[] { '\n' }, StringSplitOptions.RemoveEmptyEntries))
            {
                int eq = raw.IndexOf('=');
                if (eq < 0) continue;
                string lhs = raw.Substring(0, eq).Trim();
                string code = (lhs.StartsWith("v_") ? lhs.Substring(2) : lhs).Trim().ToLower();
                string rhs = raw.Substring(eq + 1).Trim().Trim('"', ';', ' ');
                string[] f = rhs.Split('~');
                if (f.Length < 33) continue;

                Quote q = new Quote();
                q.Code = code;
                q.Name = f[1];
                q.Price = Num(f[3]);
                double prev = Num(f[4]);
                // 停牌/无成交时 Ok=false、显示 "--"，所以原串只取有成交价的那一支。
                q.PriceText = q.Price > 0 ? f[3] : "";
                if (q.Price <= 0) { q.Price = prev; q.Ok = false; }
                else q.Ok = true;
                if (q.Ok)
                    q.Pct = f[32].Length > 0 ? Num(f[32])
                        : (prev > 0 ? (q.Price - prev) / prev * 100.0 : 0.0);
                map[code] = q;
            }
            return map;
        }

        public static Quote Probe(string code)
        {
            Dictionary<string, Quote> m = Parse(GetBody(new string[] { code }));
            Quote q = null;
            if (m.TryGetValue(code.ToLower(), out q)) return q;
            foreach (Quote v in m.Values) return v;   // key 前缀不规范时兜底
            return null;
        }

        public static List<Entry> Search(string raw)
        {
            List<Entry> list = new List<Entry>();
            string q = raw.Trim();
            if (q.Length == 0) return list;
            string low = q.ToLower();
            if (low.Length > 2 && (low.StartsWith("sh") || low.StartsWith("sz") || low.StartsWith("bj"))
                && IsAllDigits(low.Substring(2)))
                q = low.Substring(2);   // smartbox 不认带前缀的完整代码

            string url = "http://smartbox.gtimg.cn/s3/?t=all&q=" + Uri.EscapeDataString(q);
            HttpWebRequest req = (HttpWebRequest)WebRequest.Create(url);
            req.Timeout = 4000;
            req.ReadWriteTimeout = 4000;
            req.KeepAlive = false;
            req.UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64)";
            string body;
            using (HttpWebResponse resp = (HttpWebResponse)req.GetResponse())
            using (Stream s = resp.GetResponseStream())
            using (StreamReader rd = new StreamReader(s, Encoding.UTF8))
                body = rd.ReadToEnd();

            int a = body.IndexOf('"'), b = body.LastIndexOf('"');
            if (a < 0 || b <= a) return list;
            string payload = body.Substring(a + 1, b - a - 1).Trim();
            if (payload.Length == 0 || payload == "N") return list;

            foreach (string item in payload.Split('^'))
            {
                string[] f = item.Split('~');
                if (f.Length < 3) continue;
                string mkt = f[0].Trim().ToLower();
                if (mkt != "sh" && mkt != "sz" && mkt != "bj") continue;
                string code = mkt + f[1].Trim();
                if (code.Length < 6) continue;
                Entry e = new Entry();
                e.Code = code;
                e.Name = UnescapeUnicode(f[2].Trim());
                if (!list.Exists(delegate (Entry x) { return x.Code == e.Code; })) list.Add(e);
                if (list.Count >= 8) break;
            }
            return list;
        }

        private static bool IsAllDigits(string s)
        {
            if (s.Length == 0) return false;
            foreach (char c in s) if (c < '0' || c > '9') return false;
            return true;
        }

        private static string UnescapeUnicode(string s)
        {
            if (s.IndexOf('\\') < 0) return s;
            StringBuilder sb = new StringBuilder(s.Length);
            for (int i = 0; i < s.Length; i++)
            {
                if (s[i] == '\\' && i + 5 < s.Length && s[i + 1] == 'u')
                {
                    int code;
                    if (int.TryParse(s.Substring(i + 2, 4), System.Globalization.NumberStyles.HexNumber, null, out code))
                    {
                        sb.Append((char)code);
                        i += 5;
                        continue;
                    }
                }
                sb.Append(s[i]);
            }
            return sb.ToString();
        }

        private static double Num(string s)
        {
            double v;
            double.TryParse(s, System.Globalization.NumberStyles.Any,
                             System.Globalization.CultureInfo.InvariantCulture, out v);
            return v;
        }
    }

    // 行情只有这一份：托盘卡片和设置页共用同一个实例、同一次请求、同一个刷新节奏。
    internal sealed class QuoteBook
    {
        private readonly Control _ui;
        private readonly Dictionary<string, Quote> _map = new Dictionary<string, Quote>();
        private bool _busy;
        private DateTime _next = DateTime.MinValue;

        public QuoteBook(Control ui) { _ui = ui; }

        public event EventHandler Changed;

        public Quote Get(string code)
        {
            Quote q;
            return _map.TryGetValue(code, out q) ? q : null;
        }

        public void Clear() { _map.Clear(); }

        // 行情接口带回的名称比本地缓存新，顺手回写；返回是否真的有变化，调用方决定存不存盘。
        public bool SyncNames(List<Entry> entries)
        {
            bool changed = false;
            foreach (Entry e in entries)
            {
                Quote q = Get(e.Code);
                if (q == null || string.IsNullOrEmpty(q.Name) || q.Name == e.Name) continue;
                e.Name = q.Name;
                changed = true;
            }
            return changed;
        }

        public void Refresh(List<Entry> entries, bool force)
        {
            if (_busy || (!force && DateTime.Now < _next)) return;

            List<string> codes = new List<string>();
            foreach (Entry e in entries) codes.Add(e.Code);
            if (codes.Count == 0) return;

            _busy = true;
            _next = DateTime.Now.AddMilliseconds(IsTradingTime(DateTime.Now) ? 3000 : 60000);
            string[] arr = codes.ToArray();

            ThreadPool.QueueUserWorkItem(delegate
            {
                Dictionary<string, Quote> map = null;
                try { map = Api.Parse(Api.GetBody(arr)); } catch { }
                _busy = false;
                if (map == null || map.Count == 0) return;
                try
                {
                    _ui.BeginInvoke(new Action(delegate
                    {
                        if (_ui.IsDisposed) return;
                        foreach (KeyValuePair<string, Quote> kv in map) _map[kv.Key] = kv.Value;
                        if (Changed != null) Changed(this, EventArgs.Empty);
                    }));
                }
                catch { }
            });
        }

        private static bool IsTradingTime(DateTime t)
        {
            if (t.DayOfWeek == DayOfWeek.Saturday || t.DayOfWeek == DayOfWeek.Sunday) return false;
            int hm = t.Hour * 60 + t.Minute;
            return (hm >= 555 && hm <= 690) || (hm >= 780 && hm <= 900);
        }
    }

    // 卡片和设置页共用的显示格式与涨跌配色，避免两处各写一份。
    internal static class QuoteText
    {
        private static readonly Brush Up = new SolidBrush(Color.FromArgb(240, 72, 62));
        private static readonly Brush Down = new SolidBrush(Color.FromArgb(46, 190, 116));
        private static readonly Brush Flat = new SolidBrush(Color.FromArgb(170, 172, 176));

        public static string Name(Entry e, Quote q)
        {
            if (q != null && !string.IsNullOrEmpty(q.Name)) return q.Name;
            return string.IsNullOrEmpty(e.Name) ? e.Code : e.Name;
        }

        public static string Price(Quote q)
        {
            if (q == null || !q.Ok) return "--";
            // 直接用接口原串：基金/ETF 3 位、股票/指数 2 位，各自保持自己的精度。
            return string.IsNullOrEmpty(q.PriceText) ? q.Price.ToString("0.00") : q.PriceText;
        }

        public static string Pct(Quote q)
        {
            if (q == null || !q.Ok) return "-.--%";
            return (q.Pct > 0 ? "+" : "") + q.Pct.ToString("0.00") + "%";
        }

        public static Brush Brush(Quote q)
        {
            if (q == null || !q.Ok) return Flat;
            return q.Pct > 0 ? Up : (q.Pct < 0 ? Down : Flat);
        }
    }

    internal static class Program
    {
        [DllImport("user32.dll")]
        private static extern bool SetProcessDPIAware();

        [STAThread]
        private static void Main()
        {
            SetProcessDPIAware();
            Application.EnableVisualStyles();

            // 没有主窗口：平时只有托盘图标，靠消息循环挂着；
            // 点图标才弹出行情卡片，卡片里的「退出」才结束进程。
            Popup p = new Popup();
            p.ExitRequested += delegate { p.Dispose(); Application.ExitThread(); };
            Application.Run();
        }
    }

    // 平时不占任务栏：点托盘图标（左键、右键都行）才在图标上方弹出这张行情卡片。
    // 卡片底部就是原来的三项操作，等于用卡片替换了托盘的右键菜单。
    internal class Popup : Form
    {
        private const int WS_EX_TOOLWINDOW = 0x00000080;

        [DllImport("user32.dll", CharSet = CharSet.Auto)]
        private static extern IntPtr FindWindow(string cls, string win);
        [DllImport("user32.dll", CharSet = CharSet.Auto)]
        private static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string win);
        [DllImport("user32.dll")]
        private static extern bool GetWindowRect(IntPtr h, out RECT r);

        [StructLayout(LayoutKind.Sequential)]
        private struct RECT { public int Left, Top, Right, Bottom; }

        private const int PAD = 10, ROW_H = 21, COL_GAP = 20, FIELD_GAP = 8;
        private const int FOOT_GAP = 10, FOOT_H = 24, MAX_ROWS = 18;

        private sealed class Row
        {
            public Entry E;
            public Quote Q;
            public Brush B;
            public Rectangle NameR, PriceR, PctR;
        }

        private readonly List<Row> _rows = new List<Row>();
        private readonly Font _nameFont, _priceFont, _pctFont, _actFont;
        private readonly Brush _labelBrush, _actBrush;
        private readonly Timer _tick = new Timer();
        private readonly NotifyIcon _tray = new NotifyIcon();
        private readonly QuoteBook _book;
        private readonly StringFormat _sfLeft, _sfRight;
        private List<Entry> _entries;
        private SettingsForm _settingsForm;
        private Rectangle _actSettings, _actRefresh, _actExit;
        private DateTime _noDeactivateUntil = DateTime.MinValue;

        public event EventHandler ExitRequested;

        protected override CreateParams CreateParams
        {
            get
            {
                CreateParams cp = base.CreateParams;
                cp.ExStyle |= WS_EX_TOOLWINDOW;   // 不占任务栏按钮、不进 Alt+Tab
                return cp;
            }
        }

        public Popup()
        {
            FormBorderStyle = FormBorderStyle.None;
            ShowInTaskbar = false;
            TopMost = true;
            StartPosition = FormStartPosition.Manual;
            BackColor = Color.FromArgb(32, 33, 36);
            DoubleBuffered = true;
            KeyPreview = true;

            _entries = StockConfig.Load();
            _nameFont = new Font("Microsoft YaHei UI", 9f, FontStyle.Regular, GraphicsUnit.Point);
            _priceFont = new Font("Consolas", 10f, FontStyle.Bold, GraphicsUnit.Point);
            _pctFont = new Font("Consolas", 9f, FontStyle.Bold, GraphicsUnit.Point);
            _actFont = new Font("Microsoft YaHei UI", 9f, FontStyle.Regular, GraphicsUnit.Point);
            _labelBrush = new SolidBrush(Color.FromArgb(160, 163, 170));
            _actBrush = new SolidBrush(Color.FromArgb(205, 210, 218));
            _sfLeft = new StringFormat(StringFormatFlags.NoWrap);
            _sfLeft.LineAlignment = StringAlignment.Center;
            _sfRight = new StringFormat(StringFormatFlags.NoWrap);
            _sfRight.LineAlignment = StringAlignment.Center;
            _sfRight.Alignment = StringAlignment.Far;

            _tray.Icon = AppIcon();
            _tray.Text = "任务栏指标（点图标看行情）";
            _tray.Visible = true;
            _tray.MouseClick += delegate(object s, MouseEventArgs e)
            {
                if (e.Button == MouseButtons.Left || e.Button == MouseButtons.Right) Toggle();
            };
            _tray.BalloonTipTitle = "";
            Deactivate += delegate
            {
                // 弹出瞬间抢不到前台（点击发生在系统外壳窗口上）时也会收到 Deactivate，别把自己立刻关掉
                if (!Visible || DateTime.Now < _noDeactivateUntil) return;
                BeginInvoke(new Action(delegate { Hide(); }));   // 点别处就收起来，跟菜单一样
            };

            _tick.Interval = 1000;
            _tick.Tick += OnTick;
            _tick.Start();

            _book = new QuoteBook(this);
            _book.Changed += delegate
            {
                // 设置页开着时由它自己负责回写名称，这里不能拿卡片手里的旧列表存盘，
                // 否则会把设置页刚做的增删/重排覆盖掉
                if (!Visible) return;
                if (_book.SyncNames(_entries)) { try { StockConfig.Save(_entries); } catch { } }
                LayoutCard();
                Invalidate();
            };
        }

        private void Toggle()
        {
            if (Visible) { Hide(); return; }

            _entries = StockConfig.Load();     // 设置页里可能刚改过

            LayoutCard();
            PlaceAboveTray();
            _noDeactivateUntil = DateTime.Now.AddMilliseconds(400);
            Show();
            Activate();
            _book.Refresh(_entries, true);
            Invalidate();
        }

        private void PlaceAboveTray()
        {
            int x, y;
            IntPtr tb = FindWindow("Shell_TrayWnd", null);
            RECT tr;
            if (tb != IntPtr.Zero && GetWindowRect(tb, out tr))
            {
                // 用任务栏所在那块屏幕（多显示器时鼠标可能在另一块上）
                Rectangle area = Screen.FromRectangle(new Rectangle(tr.Left, tr.Top, tr.Right - tr.Left, tr.Bottom - tr.Top)).WorkingArea;
                int right = tr.Right;
                IntPtr notify = FindWindowEx(tb, IntPtr.Zero, "TrayNotifyWnd", null);
                RECT nr;
                if (notify != IntPtr.Zero && GetWindowRect(notify, out nr)) right = nr.Right;
                x = right - Width - 12;
                y = tr.Top - Height - 8;      // 贴在任务栏上沿，也就是托盘图标上方
                x = Math.Max(area.Left + 8, Math.Min(x, area.Right - Width - 8));
                y = Math.Max(area.Top + 8, y);
            }
            else
            {
                Rectangle area = Screen.PrimaryScreen.WorkingArea;
                x = area.Right - Width - 12;
                y = area.Bottom - Height - 48;
            }
            Location = new Point(x, y);
        }

        private void LayoutCard()
        {
            _rows.Clear();
            int n = _entries.Count;

            using (Graphics g = CreateGraphics())
            {
                int nameW = 40, priceW = 40, pctW = 40;
                foreach (Entry e in _entries)
                {
                    Quote q = _book.Get(e.Code);
                    nameW = Math.Max(nameW, (int)Math.Ceiling(g.MeasureString(QuoteText.Name(e, q), _nameFont).Width));
                    priceW = Math.Max(priceW, (int)Math.Ceiling(g.MeasureString(QuoteText.Price(q), _priceFont).Width));
                    pctW = Math.Max(pctW, (int)Math.Ceiling(g.MeasureString(QuoteText.Pct(q), _pctFont).Width));
                }

                int colW = nameW + FIELD_GAP + priceW + FIELD_GAP + pctW;
                int perCol = Math.Max(1, Math.Min(MAX_ROWS, n));
                int cols = Math.Max(1, (n + perCol - 1) / perCol);
                int rowsUsed = Math.Min(perCol, Math.Max(1, n));

                for (int i = 0; i < n; i++)
                {
                    int col = i / perCol, row = i % perCol;
                    int x = PAD + col * (colW + COL_GAP);
                    int y = PAD + row * ROW_H;

                    Entry e = _entries[i];
                    Quote q = _book.Get(e.Code);

                    Row r = new Row();
                    r.E = e; r.Q = q; r.B = QuoteText.Brush(q);
                    r.NameR = new Rectangle(x, y, nameW, ROW_H);
                    r.PriceR = new Rectangle(x + nameW + FIELD_GAP, y, priceW, ROW_H);
                    r.PctR = new Rectangle(r.PriceR.Right + FIELD_GAP, y, pctW, ROW_H);
                    _rows.Add(r);
                }

                int footY = PAD + rowsUsed * ROW_H + FOOT_GAP;

                // 三个操作均分整行：设置靠左、退出靠右、刷新居中
                int sw = ActWidth(g, "设置"), rw = ActWidth(g, "刷新"), ew = ActWidth(g, "退出");

                int rowW = PAD + cols * (colW + COL_GAP) - COL_GAP + PAD;
                int footW = PAD + sw + COL_GAP + rw + COL_GAP + ew + PAD;
                int w = Math.Max(rowW, footW);

                _actSettings = new Rectangle(PAD, footY, sw, FOOT_H);
                _actExit = new Rectangle(w - PAD - ew, footY, ew, FOOT_H);
                _actRefresh = new Rectangle((_actSettings.Right + _actExit.Left) / 2 - rw / 2, footY, rw, FOOT_H);

                int h = footY + FOOT_H + PAD - 4;
                ClientSize = new Size(w, h);
            }
        }

        private int ActWidth(Graphics g, string text)
        {
            return (int)Math.Ceiling(g.MeasureString(text, _actFont).Width) + 2;
        }

        private void OnTick(object sender, EventArgs e)
        {
            if (!Visible) return;
            _book.Refresh(_entries, false);
        }

        private void OpenSettings()
        {
            if (_settingsForm != null) { _settingsForm.Activate(); return; }

            SettingsForm f = new SettingsForm(_entries, _book);
            _settingsForm = f;
            f.FormClosed += delegate
            {
                _settingsForm = null;
                f.Dispose();
                // 设置页里的改动是即时存盘的，窗口关掉后直接按磁盘内容重载
                _entries = StockConfig.Load();
                _book.Clear();
                _book.Refresh(_entries, true);
            };
            f.Show();
        }

        protected override bool ProcessCmdKey(ref Message msg, Keys keyData)
        {
            if (keyData == Keys.Escape && Visible) { Hide(); return true; }
            return base.ProcessCmdKey(ref msg, keyData);
        }

        protected override void OnMouseMove(MouseEventArgs e)
        {
            base.OnMouseMove(e);
            bool over = _actSettings.Contains(e.Location) || _actRefresh.Contains(e.Location) || _actExit.Contains(e.Location);
            Cursor = over ? Cursors.Hand : Cursors.Default;
        }

        protected override void OnMouseClick(MouseEventArgs e)
        {
            base.OnMouseClick(e);
            if (_actExit.Contains(e.Location))
            {
                Hide();
                if (ExitRequested != null) ExitRequested(this, EventArgs.Empty);
                return;
            }
            if (_actSettings.Contains(e.Location)) { Hide(); OpenSettings(); return; }
            if (_actRefresh.Contains(e.Location)) { _book.Refresh(_entries, true); }
        }

        protected override void OnPaint(PaintEventArgs e)
        {
            Graphics g = e.Graphics;
            g.TextRenderingHint = System.Drawing.Text.TextRenderingHint.ClearTypeGridFit;
            using (Pen b = new Pen(Color.FromArgb(70, 72, 78)))
                g.DrawRectangle(b, 0, 0, ClientSize.Width - 1, ClientSize.Height - 1);

            foreach (Row r in _rows)
            {
                g.DrawString(QuoteText.Name(r.E, r.Q), _nameFont, _labelBrush, r.NameR, _sfLeft);
                g.DrawString(QuoteText.Price(r.Q), _priceFont, r.B, r.PriceR, _sfRight);
                g.DrawString(QuoteText.Pct(r.Q), _pctFont, r.B, r.PctR, _sfRight);
            }

            if (_rows.Count == 0)
                g.DrawString("还没有标的，点下面的「设置」添加", _actFont, _labelBrush, new Point(PAD, PAD));

            int sepY = _actSettings.Top - FOOT_GAP / 2;
            using (Pen sp = new Pen(Color.FromArgb(56, 58, 64)))
                g.DrawLine(sp, PAD, sepY, ClientSize.Width - PAD, sepY);

            g.DrawString("设置", _actFont, _actBrush, _actSettings, _sfLeft);
            g.DrawString("刷新", _actFont, _actBrush, _actRefresh, _sfLeft);
            g.DrawString("退出", _actFont, _actBrush, _actExit, _sfLeft);
        }

        private static Icon _appIcon;

        // 用 exe 里嵌的图标（csc /win32icon:app.ico），托盘、任务管理器、资源管理器三处一致
        private static Icon AppIcon()
        {
            if (_appIcon != null) return _appIcon;
            try { _appIcon = Icon.ExtractAssociatedIcon(Application.ExecutablePath); } catch { }
            if (_appIcon == null) _appIcon = SystemIcons.Application;
            return _appIcon;
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                _tick.Dispose(); _tray.Dispose();
                _nameFont.Dispose(); _priceFont.Dispose(); _pctFont.Dispose(); _actFont.Dispose();
                _labelBrush.Dispose(); _actBrush.Dispose();
                _sfLeft.Dispose(); _sfRight.Dispose();
            }
            base.Dispose(disposing);
        }
    }

    internal class SettingsForm : Form
    {
        private readonly List<Entry> _entries = new List<Entry>();
        private readonly ListBox _list = new ListBox();
        private readonly ComboBox _combo = new ComboBox();
        private readonly List<Entry> _sugData = new List<Entry>();
        private readonly Label _status = new Label();
        private readonly CheckBox _auto = new CheckBox();
        private readonly Timer _searchTick = new Timer();
        private readonly Timer _tick = new Timer();
        private readonly QuoteBook _book;
        private readonly StringFormat _sfLeft, _sfRight;
        private readonly Brush _codeBrush, _nameBrush, _selBrush;
        private Button _add;
        private int _searchGen;
        private bool _filling;
        private bool _autoBusy;
        private bool _composing;
        private ImeWatcher _imeWatch;

        // 下拉只能朝下弹（方向不动），正好压在输入法候选窗上。所以改成：输入法组字期间
        // 不弹下拉，开始组字时把已经弹开的下拉先收起来，上屏后再补搜。
        private const int WM_IME_STARTCOMPOSITION = 0x010D;
        private const int WM_IME_ENDCOMPOSITION = 0x010E;
        private const int CB_GETCOMBOBOXINFO = 0x0164;

        [DllImport("user32.dll", CharSet = CharSet.Auto)]
        private static extern IntPtr SendMessage(IntPtr h, int msg, IntPtr w, ref ComboInfo l);

        [StructLayout(LayoutKind.Sequential)]
        private struct RECT { public int Left, Top, Right, Bottom; }

        [StructLayout(LayoutKind.Sequential)]
        private struct ComboInfo
        {
            public int cbSize;
            public RECT rcItem, rcButton;
            public int stateButton;
            public IntPtr hwndCombo, hwndItem, hwndList;
        }

        // 组字消息发给输入框里的原生 EDIT（ComboBox 的 hwndItem），WinForms 不包装它。
        // 句柄直接子类化，posted 和 sent 两种送法都能收到。
        private sealed class ImeWatcher : NativeWindow
        {
            public SettingsForm Owner;

            protected override void WndProc(ref Message m)
            {
                if (m.Msg == WM_IME_STARTCOMPOSITION) Owner.SetComposing(true);
                else if (m.Msg == WM_IME_ENDCOMPOSITION) Owner.SetComposing(false);
                base.WndProc(ref m);
            }
        }

        private void SetComposing(bool on)
        {
            if (IsDisposed || _composing == on) return;
            _composing = on;
            _searchTick.Stop();
            if (on) _combo.DroppedDown = false;   // 候选窗要出来了，让位
            else _searchTick.Start();             // 上屏后再搜，这时候选窗已经关掉
        }

        private void HookIme()
        {
            if (_imeWatch != null || !_combo.IsHandleCreated) return;
            ComboInfo ci = new ComboInfo();
            ci.cbSize = Marshal.SizeOf(typeof(ComboInfo));
            SendMessage(_combo.Handle, CB_GETCOMBOBOXINFO, IntPtr.Zero, ref ci);
            if (ci.hwndItem == IntPtr.Zero) return;
            _imeWatch = new ImeWatcher();
            _imeWatch.Owner = this;
            _imeWatch.AssignHandle(ci.hwndItem);
        }

        public SettingsForm(List<Entry> src, QuoteBook book)
        {
            _book = book;
            foreach (Entry e in src)
            {
                Entry c = new Entry(); c.Code = e.Code; c.Name = e.Name;
                _entries.Add(c);
            }

            Text = "任务栏指标 · 股票设置";
            ClientSize = new Size(340, 340);
            FormBorderStyle = FormBorderStyle.FixedDialog;
            MaximizeBox = false;
            MinimizeBox = false;
            StartPosition = FormStartPosition.CenterScreen;
            Font = new Font("Microsoft YaHei UI", 9f);
            BackColor = Color.FromArgb(246, 247, 249);
            Padding = new Padding(0);

            _sfLeft = new StringFormat(StringFormatFlags.NoWrap);
            _sfLeft.LineAlignment = StringAlignment.Center;
            _sfRight = new StringFormat(StringFormatFlags.NoWrap);
            _sfRight.LineAlignment = StringAlignment.Center;
            _sfRight.Alignment = StringAlignment.Far;
            _codeBrush = new SolidBrush(Color.FromArgb(110, 114, 122));
            _nameBrush = new SolidBrush(Color.FromArgb(32, 33, 36));
            _selBrush = new SolidBrush(Color.White);

            // 自绘行：代码 / 名称 / 价格 / 涨跌幅，行情与托盘卡片同源
            _list.SetBounds(14, 14, 312, 196);
            _list.IntegralHeight = false;
            _list.HorizontalScrollbar = false;
            _list.DrawMode = DrawMode.OwnerDrawFixed;
            _list.ItemHeight = 22;
            _list.DrawItem += DrawRow;
            Controls.Add(_list);

            _combo.SetBounds(14, 222, 200, 26);
            _combo.DropDownStyle = ComboBoxStyle.DropDown;
            _combo.DropDownHeight = 180;
            _combo.MaxLength = 32;
            _combo.KeyDown += delegate (object s, KeyEventArgs e)
            {
                if (e.KeyCode != Keys.Enter) return;
                OnAdd(s, e);
                e.SuppressKeyPress = true;
            };
            _combo.TextChanged += delegate
            {
                if (_filling) return;
                _searchTick.Stop();
                _searchTick.Start();
            };
            // 用 SelectionChangeCommitted：用户真正从下拉里挑中一项时才触发，
            // 程序自己填充候选项/重置选项时不会误触发（SelectedIndexChanged 会）
            _combo.SelectionChangeCommitted += delegate
            {
                Entry sel = SelSug();
                if (sel == null) return;
                _searchGen++;
                _searchTick.Stop();
                // 关闭下拉是异步的：若此刻就清空 Items，等关闭回调跑完会把输入框
                // 覆盖成空字符串；所以先收起，等它关完再清列表、填代码
                _filling = true;
                _combo.DroppedDown = false;
                _filling = false;
                BeginInvoke(new Action(delegate
                {
                    if (IsDisposed) return;
                    // 关闭下拉触发的那次 TextChanged 可能已经排了一次搜索，取消它，
                    // 否则搜到结果后会把下拉又弹开、把输入框改回「名称+代码」
                    _searchTick.Stop();
                    _searchGen++;
                    _filling = true;
                    _combo.Items.Clear();
                    _sugData.Clear();
                    _combo.Text = sel.Code;
                    _combo.SelectionStart = _combo.Text.Length;
                    _filling = false;
                }));
            };
            Controls.Add(_combo);
            _combo.HandleCreated += delegate { HookIme(); };

            _add = Btn("添加", 222, 220, 104, 30, OnAdd);
            Controls.Add(_add);

            Controls.Add(Btn("删除", 14, 260, 62, 32, OnDelete));
            Controls.Add(Btn("上移", 84, 260, 62, 32, OnUp));
            Controls.Add(Btn("下移", 154, 260, 62, 32, OnDown));

            _auto.Text = "开机自动启动";
            _auto.SetBounds(222, 266, 104, 22);
            _auto.CheckedChanged += OnAutoChanged;
            _autoBusy = true;
            _auto.Checked = AutoRun.IsEnabled();
            _autoBusy = false;
            Controls.Add(_auto);

            _status.SetBounds(14, 304, 312, 22);
            _status.ForeColor = Color.FromArgb(90, 94, 100);
            Controls.Add(_status);

            _searchTick.Interval = 350;
            _searchTick.Tick += delegate { _searchTick.Stop(); DoSearch(); };

            // 设置页开着的时候卡片是收起的，得由这里按同一节奏驱动那份共享行情
            _tick.Interval = 1000;
            _tick.Tick += delegate { _book.Refresh(_entries, false); };
            _tick.Start();

            _book.Changed += OnQuotesChanged;
            FormClosed += delegate
            {
                if (_imeWatch != null) _imeWatch.ReleaseHandle();
                _book.Changed -= OnQuotesChanged;
                _tick.Stop(); _tick.Dispose();
                _searchTick.Stop(); _searchTick.Dispose();
            };

            RefreshList();
            Load += delegate { _book.Refresh(_entries, true); };
        }

        private void OnQuotesChanged(object sender, EventArgs e)
        {
            if (IsDisposed) return;
            if (_book.SyncNames(_entries)) { try { StockConfig.Save(_entries); } catch { } }
            _list.Invalidate();
        }

        private void DrawRow(object sender, DrawItemEventArgs e)
        {
            if (e.Index < 0 || e.Index >= _entries.Count) return;

            Entry en = _entries[e.Index];
            Quote q = _book.Get(en.Code);
            bool sel = (e.State & DrawItemState.Selected) != 0;

            e.DrawBackground();
            Graphics g = e.Graphics;
            g.TextRenderingHint = System.Drawing.Text.TextRenderingHint.ClearTypeGridFit;

            Rectangle b = e.Bounds;
            int codeW = 66, priceW = 64, pctW = 60;
            Rectangle codeR = new Rectangle(b.Left + 4, b.Top, codeW, b.Height);
            Rectangle nameR = new Rectangle(codeR.Right, b.Top, b.Right - codeR.Right - priceW - pctW - 8, b.Height);
            Rectangle priceR = new Rectangle(b.Right - pctW - priceW - 4, b.Top, priceW, b.Height);
            Rectangle pctR = new Rectangle(b.Right - pctW - 4, b.Top, pctW, b.Height);

            Brush codeBrush = sel ? _selBrush : _codeBrush;
            Brush nameBrush = sel ? _selBrush : _nameBrush;
            Brush quoteBrush = sel ? _selBrush : QuoteText.Brush(q);

            g.DrawString(en.Code, _list.Font, codeBrush, codeR, _sfLeft);
            g.DrawString(QuoteText.Name(en, q), _list.Font, nameBrush, nameR, _sfLeft);
            g.DrawString(QuoteText.Price(q), _list.Font, quoteBrush, priceR, _sfRight);
            g.DrawString(QuoteText.Pct(q), _list.Font, quoteBrush, pctR, _sfRight);
        }

        private Button Btn(string text, int x, int y, int w, int h, EventHandler click)
        {
            Button b = new Button();
            b.Text = text;
            b.SetBounds(x, y, w, h);
            b.Click += click;
            return b;
        }

        private void Status(string text)
        {
            _status.Text = text;
        }

        private void RefreshList()
        {
            int sel = _list.SelectedIndex;
            _list.BeginUpdate();
            _list.Items.Clear();
            foreach (Entry e in _entries) _list.Items.Add(e.Code);
            _list.EndUpdate();
            if (sel >= 0 && sel < _list.Items.Count) _list.SelectedIndex = sel;
            _list.Invalidate();
        }

        private void OnAdd(object sender, EventArgs e)
        {
            string code = Normalize(_combo.Text);
            if (code != null) { AddCode(code); return; }

            string raw = _combo.Text.Trim();
            if (raw.Length == 0) { Status("先输入代码，或输入中文/拼音关键字搜索"); return; }

            Entry pick = SelSug();
            if (pick == null && _sugData.Count > 0) pick = _sugData[0];
            if (pick == null) { Status("没搜到匹配的标的，换个关键字试试"); return; }
            AddCode(pick.Code);
        }

        private void AddCode(string code)
        {
            code = code.Trim().ToLower();
            if (code.Length == 0) return;
            if (_entries.Exists(delegate (Entry x) { return x.Code == code; }))
            {
                Status("已经在列表里了：" + code);
                return;
            }

            _add.Enabled = false;
            Status("正在查询 " + code + " …");
            ThreadPool.QueueUserWorkItem(delegate
            {
                Quote q = null;
                try { q = Api.Probe(code); } catch { }
                try
                {
                    BeginInvoke(new Action(delegate
                    {
                        if (IsDisposed) return;
                        _add.Enabled = true;
                        if (q == null || string.IsNullOrEmpty(q.Name))
                        {
                            Status("查不到 " + code + "，确认代码是否正确");
                            return;
                        }
                        string canon = string.IsNullOrEmpty(q.Code) ? code : q.Code.ToLower();
                        if (_entries.Exists(delegate (Entry x) { return x.Code == canon; }))
                        {
                            Status("已经在列表里了：" + canon);
                            return;
                        }
                        Entry en = new Entry();
                        en.Code = canon;
                        en.Name = q.Name;
                        _entries.Add(en);
                        RefreshList();
                        _list.SelectedIndex = _entries.Count - 1;
                        _book.Refresh(_entries, true);   // 新行立刻带出价格，不用等下一个刷新周期
                        ClearSuggestions();
                        _filling = true;
                        _combo.Text = "";
                        _filling = false;
                        _searchGen++;
                        string msg = "已添加 " + q.Name + "，现价 " + (q.Price > 0 ? QuoteText.Price(q) : "—");
                        try
                        {
                            StockConfig.Save(_entries);   // 添加即存盘，不用再点「保存」
                            msg += " · 已保存";
                        }
                        catch (Exception ex)
                        {
                            msg += " · 写盘失败：" + ex.Message;
                        }
                        Status(msg);
                    }));
                }
                catch { }
            });
        }

        private void DoSearch()
        {
            if (IsDisposed) return;
            // 组字期间不弹下拉：下拉会盖住输入法候选窗。上屏时 SetComposing(false) 会再搜一次
            if (_composing) return;
            string raw = _combo.Text.Trim();
            if (raw.Length == 0) { ClearSuggestions(); return; }

            int gen = ++_searchGen;
            ThreadPool.QueueUserWorkItem(delegate
            {
                List<Entry> found = null;
                try { found = Api.Search(raw); } catch { }
                try
                {
                    BeginInvoke(new Action(delegate
                    {
                        if (IsDisposed || gen != _searchGen) return;
                        // 搜索在途时用户又开始组字了：这次结果就别弹，等上屏后 SetComposing(false) 补搜
                        if (_composing) return;
                        ClearSuggestions();
                        if (found == null || found.Count == 0)
                        {
                            _combo.DroppedDown = false;   // 没结果就别弹一个空下拉
                            return;
                        }
                        foreach (Entry e in found) _sugData.Add(e);
                        _filling = true;
                        // 行首补一个零宽空格：原生下拉会做"前缀匹配"，输入的文字正好是某条候选的开头
                        // （比如输入"招"）时，弹开下拉的瞬间就把整条文字塞进编辑框并全选，下一个字就把
                        // 输入覆盖掉。零宽空格让前缀永远匹配不上，显示上看不见，选中仍靠索引映射。
                        foreach (Entry e in _sugData) _combo.Items.Add("\u200B" + e.Name + "   " + e.Code);
                        _combo.SelectedIndex = -1;   // 否则第一项被自动选中，用户再点它就不会触发选中事件
                        _filling = false;
                        _combo.DroppedDown = true;
                        Cursor.Current = Cursors.Default;
                    }));
                }
                catch { }
            });
        }

        private void ClearSuggestions()
        {
            _sugData.Clear();
            // Items.Clear() 是原生的 CB_RESETCONTENT，会把编辑框光标打回开头；不还原的话，
            // 用户下一个字会插到输入的最前面（"6"+"0" 变成 "06"）
            int caret = _combo.SelectionStart;
            int selLen = _combo.SelectionLength;
            _filling = true;
            _combo.Items.Clear();
            _filling = false;
            int n = _combo.Text.Length;
            _combo.SelectionStart = Math.Min(caret, n);
            _combo.SelectionLength = Math.Min(selLen, n - _combo.SelectionStart);
        }

        private Entry SelSug()
        {
            int i = _combo.SelectedIndex;
            if (i < 0 || i >= _sugData.Count) return null;
            return _sugData[i];
        }


        private void OnAutoChanged(object sender, EventArgs e)
        {
            if (_autoBusy) return;
            try
            {
                AutoRun.Set(_auto.Checked);
                Status(_auto.Checked ? "已设为开机自动启动" : "已取消开机自动启动");
            }
            catch (Exception ex)
            {
                _autoBusy = true;
                _auto.Checked = AutoRun.IsEnabled();
                _autoBusy = false;
                Status("设置开机自启失败：" + ex.Message);
            }
        }

        private string Normalize(string raw)
        {
            string s = raw.Trim().ToLower().Replace(" ", "");
            if (s.Length == 8 && (s.StartsWith("sh") || s.StartsWith("sz") || s.StartsWith("bj"))
                && IsDigits(s.Substring(2)))
                return s;
            return null;
        }

        private static bool IsDigits(string s)
        {
            if (s.Length == 0) return false;
            foreach (char c in s) if (c < '0' || c > '9') return false;
            return true;
        }

        private void OnDelete(object sender, EventArgs e)
        {
            int i = _list.SelectedIndex;
            if (i < 0) { Status("先选中一行再删除"); return; }
            if (_entries.Count <= 1) { Status("至少要保留一只标的"); return; }
            _entries.RemoveAt(i);
            RefreshList();
            Status(SaveNow("已删除"));
        }

        private void OnUp(object sender, EventArgs e)
        {
            int i = _list.SelectedIndex;
            if (i <= 0) return;
            Entry t = _entries[i];
            _entries[i] = _entries[i - 1];
            _entries[i - 1] = t;
            RefreshList();
            _list.SelectedIndex = i - 1;
            Status(SaveNow("顺序已调整"));
        }

        private void OnDown(object sender, EventArgs e)
        {
            int i = _list.SelectedIndex;
            if (i < 0 || i >= _entries.Count - 1) return;
            Entry t = _entries[i];
            _entries[i] = _entries[i + 1];
            _entries[i + 1] = t;
            RefreshList();
            _list.SelectedIndex = i + 1;
            Status(SaveNow("顺序已调整"));
        }

        // 所有修改立即落盘，不再需要「保存」按钮
        private string SaveNow(string what)
        {
            try
            {
                StockConfig.Save(_entries);
                return what + " · 已保存";
            }
            catch (Exception ex)
            {
                return what + " · 写盘失败：" + ex.Message;
            }
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                _sfLeft.Dispose(); _sfRight.Dispose();
                _codeBrush.Dispose(); _nameBrush.Dispose(); _selBrush.Dispose();
            }
            base.Dispose(disposing);
        }
    }
}
