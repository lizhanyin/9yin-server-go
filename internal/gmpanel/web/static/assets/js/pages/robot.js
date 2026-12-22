// robot.js —— 在线机器人和离线机器人（world echo `gm robot`，无目标玩家）：两类机器人各自的
// 总数上限与每张图（主城 / 门派）的投放目标、生效数、在场数；启停、清空配置。
//
// 在线机器人＝无主的 AI 玩家（按图游荡），离线机器人＝合成的离线化身（站在打工位）。数量口径
// 「每图为准、总数封顶」（world botfarm.go botFarmEffective）：各图生效数之和不超过总数，超过
// 按比例缩。配置落 world 数据根的 robot_farm.json、启动自动上线。投放器每秒对账，在场数一直在
// 变——页内每 5 秒重读（有没提交的输入时不重画），不进全局轮询。
(function () {
  "use strict";
  const { h, icon, btn, card, table, setKids } = UI;

  const KINDS = [
    { kind: "online", title: "在线机器人", icon: "users", sub: "gm robot online total|set · 无主的 AI 玩家，在图里游荡" },
    { kind: "offline", title: "离线机器人", icon: "user", sub: "gm robot offline total|set · 合成的离线化身，站在打工位" },
  ];
  const POLL_MS = 5000;

  Pages.robot = {
    title: "在线机器人和离线机器人",
    desc: "按图投放在线机器人（常驻 AI 玩家）与离线机器人（合成离线化身）：总数封顶、每图目标（world echo gm robot，落盘）",
    icon: "users",
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);
      const banner = h("div"); // 读数取不到时的错误条（带重试），页根首块
      root.appendChild(banner);
      let seq = 0; // 最新一次全量读数请求序：迟到的旧读数不作数
      let busy = false; // 有动作在途：不叠加
      const errLine = (text) => h("div", { class: "ratio-err" }, [icon("circle-alert", "sm"), "读不到机器人读数：" + text, " ", h("span", { class: "link", onClick: () => load() }, ["重试"])]);

      async function load() {
        const my = ++seq;
        await S.loadRobots();
        if (my === seq) render();
      }
      // act 发一条命令并回显；resolve true = 成功（调用方据此重读）
      async function act(promise, what) {
        try {
          const lines = await promise;
          UI.setOp("✔ " + ((lines && lines[0]) || what));
          return true;
        } catch (e) {
          UI.toast((e && e.message) || String(e), "error", "机器人");
          return false;
        }
      }

      /* ---- 一类机器人一张卡：总数上限 + 逐图表格 ---- */
      const cards = {};
      for (const k of KINDS) {
        const stat = h("span", { class: "dim mono", style: "font-size:11px" });
        const total = h("input", { class: "inp", type: "number", min: "0", style: "width:110px", placeholder: "0", "aria-label": k.title + "总数上限", autocomplete: "off" });
        total._default = "";
        const cols = [{ title: "图" }, { title: "类别" }];
        if (k.kind === "offline") cols.push({ title: "打工" });
        cols.push({ title: "每图目标" }, { title: "生效" }, { title: "在场" });
        const t = table(cols);
        const setTotal = async () => {
          if (busy) return;
          busy = true;
          const done = await act(S.setRobotTotal(k.kind, total.value.trim() || "0"), "设" + k.title + "总数上限");
          busy = false;
          if (done) {
            total._default = total.value.trim(); // 已提交：重读时可以重画了
            UI.toast(k.title + "总数上限 = " + (total.value.trim() || "0"), "ok", "机器人");
            await load();
          }
        };
        root.appendChild(card({ title: k.title, icon: k.icon, sub: k.sub, body: h("div", {}, [
          h("div", { class: "toolbar", style: "flex-wrap:wrap" }, [
            h("span", { class: "dim" }, ["总数上限"]), total,
            btn("设总数", { icon: "check", sm: true, onClick: setTotal }),
            h("span", { class: "grow" }), stat,
          ]),
          t.el,
          h("div", { class: "hint", style: "margin-top:10px" }, [k.kind === "online"
            ? "每图填的是投放目标，总数是上限：各图目标之和超过总数时按比例缩（「生效」列），不足总数不补。机器人落在图内随机位置、在锚点之间游荡；本图没有真人时休眠。配置落盘，world 重启后自动上线。"
            : "每图填的是投放目标，总数是上限（口径同在线机器人）。只投有打工站位的图（「打工」列为 0 的图填不了）；化身站在打工位循环走位做动作，可被打赏、绑票（每个绑票人每天对离线机器人的成交有上限）。"]),
        ]) }).el);
        cards[k.kind] = { stat, total, table: t, cols: cols.length };
      }

      // 设某图目标（空 / 0＝撤）→ gm robot <类别> set <图> <N> → 重读
      async function setScene(kind, sc, inp) {
        if (busy || (kind === "offline" && sc.jobs === 0)) return; // 没有打工站位的图投不了
        busy = true;
        const value = inp.value.trim() || "0";
        const done = await act(S.setRobotScene(kind, sc.resource, value), "设 " + sc.resource + " " + value);
        busy = false;
        if (done) {
          inp._default = inp.value.trim(); // 已提交：重读时可以重画了
          UI.toast(sc.name + "：" + value + "（" + kind + "）", "ok", "机器人");
          await load();
        }
      }

      /* ---- 启停 / 清空 ---- */
      const switchBtn = btn("按配置上线", { icon: "play", sm: true, cls: "btn-primary", onClick: async () => {
        if (busy) return;
        busy = true;
        const done = await act(S.robotSwitch(true), "按配置上线");
        busy = false;
        if (done) {
          UI.toast("已按配置上线", "ok", "机器人");
          await load();
        }
      } });
      const stopBtn = btn("全部下场", { icon: "square", sm: true, onClick: async () => {
        const d = S.robots;
        const n = d ? d.online.live + d.offline.live : 0;
        const ok = await UI.confirm({ title: "机器人全部下场", message: (n ? "当前在场 " + n + " 个，" : "") + "两类机器人全部下场，配置保留；之后点「按配置上线」可恢复。", tone: "danger", okText: "全部下场" });
        if (!ok || busy) return;
        busy = true;
        const done = await act(S.robotSwitch(false), "全部下场");
        busy = false;
        if (done) {
          UI.toast("机器人已全部下场", "ok", "机器人");
          await load();
        }
      } });
      const clearBtn = btn("清空配置", { icon: "trash", sm: true, cls: "btn-danger", onClick: async () => {
        const ok = await UI.confirm({ title: "清空机器人配置", message: "两类机器人的总数与每图目标全部清零并落盘（在场的随之下场）。只能逐项重填。", tone: "danger", okText: "清空" });
        if (!ok || busy) return;
        busy = true;
        const done = await act(S.clearRobots(), "清空配置");
        busy = false;
        if (done) {
          UI.toast("配置已清空", "ok", "机器人");
          await load();
        }
      } });
      root.appendChild(card({ noHead: true, tight: true, body: h("div", { class: "toolbar", style: "flex-wrap:wrap" }, [
        switchBtn, stopBtn, clearBtn, btn("刷新", { icon: "refresh", sm: true, onClick: () => load() }),
        h("span", { class: "dim", style: "font-size:12px" }, ["gm robot start | stop | clear"]),
      ]) }).el);

      function render() {
        const d = S.robots;
        // 有没提交的输入（总数框 / 某行的目标框改了还没点「设」），或焦点正停在这张卡的表格里（刚点进去
        // 还没打字：重画会把这个输入框换掉、焦点就丢了，之后敲的数字落空），就不重画。
        const dirty = (c) => c.total.value !== c.total._default || c.table.el.contains(document.activeElement) ||
          Array.from(c.table.tb.children).some((tr) => {
            const inp = tr.querySelectorAll("input")[0];
            return inp && inp.value !== inp._default;
          });
        banner.replaceChildren(S.robotsError ? errLine(S.robotsError) : "");
        if (!d) {
          const text = S.robotsError ? "没有取到机器人读数" : "读取中…";
          for (const k of KINDS) {
            cards[k.kind].stat.textContent = "";
            cards[k.kind].table.setRows([UI.emptyRow(cards[k.kind].cols, text, "users")]);
          }
          switchBtn.disabled = stopBtn.disabled = clearBtn.disabled = true;
          return;
        }
        switchBtn.disabled = clearBtn.disabled = false;
        stopBtn.disabled = !d.on;
        for (const k of KINDS) {
          const c = cards[k.kind];
          const g = d[k.kind];
          const want = d.scenes.reduce((n, sc) => n + (k.kind === "online" ? sc.onlineTarget : sc.offlineTarget), 0);
          const over = want > g.cap ? "（各图目标之和 " + want + " 超过总数，已按比例缩）" : want < g.cap ? "（各图目标之和 " + want + "，不足总数 " + (g.cap - want) + "）" : "";
          setKids(c.stat,
            h("span", { class: "dim" }, ["目标"]),
            h("span", { class: "ratio-v" }, [String(g.target)]),
            UI.chip("封顶", g.cap),
            UI.chip("在场", g.live),
            over ? h("span", { class: "badge accent", style: "margin-left:6px" }, [h("i", { class: "dot" }), over]) : null,
            d.on ? null : h("span", { class: "badge idle", style: "margin-left:6px" }, [h("i", { class: "dot" }), "开关关着"]),
          );
          if (!dirty(c)) {
            c.total.value = c.total._default = String(g.cap);
            c.table.setRows(sceneRows(k.kind, d.scenes));
          }
        }
      }

      // sceneRows 逐图一行：图（中文名 + resource）/ 类别 /（打工）/ 每图目标（输入 + 设）/ 生效 / 在场
      function sceneRows(kind, scenes) {
        const offline = kind === "offline";
        const rows = scenes.map((sc) => {
          const target = offline ? sc.offlineTarget : sc.onlineTarget;
          const eff = offline ? sc.offlineEffective : sc.onlineEffective;
          const live = offline ? sc.offlineLive : sc.onlineLive;
          const locked = offline && sc.jobs === 0;
          const inp = h("input", { class: "inp", type: "number", min: "0", style: "width:90px", placeholder: "0", value: target ? String(target) : "",
            "aria-label": sc.resource + " 每图目标", autocomplete: "off", disabled: locked, title: locked ? "这张图没有打工站位，投不了离线机器人" : "" });
          inp._default = target ? String(target) : "";
          const cells = [
            h("td", {}, [h("b", {}, [sc.name || sc.resource]), h("div", { class: "dim mono", style: "font-size:11px" }, [sc.resource])]),
            h("td", {}, [sc.category]),
          ];
          if (offline) {
            cells.push(h("td", { class: "num" + (sc.jobs ? "" : " dim") }, [String(sc.jobs)]));
          }
          cells.push(
            h("td", {}, [h("div", { class: "toolbar", style: "gap:6px" }, [inp, btn("设", { sm: true, disabled: locked, onClick: () => setScene(kind, sc, inp) })])]),
            h("td", { class: "num" }, [String(eff)]),
            h("td", { class: "num" + (live === eff ? "" : " dim"), title: live === eff ? "与生效数一致" : "投放器每秒对账，在补 / 在撤" }, [String(live)]),
          );
          return h("tr", {}, cells);
        });
        return rows.length ? rows : [UI.emptyRow(offline ? 6 : 5, "（场景表缺席：数据根缺 scenedata）", "map")];
      }

      render();
      load();
      const timer = setInterval(() => { if (!busy && !S.robotsError) load(); }, POLL_MS);
      return { refresh: () => {}, destroy: () => clearInterval(timer) }; // 页内 5 秒重读在场数，不进全局轮询
    },
  };
})();
