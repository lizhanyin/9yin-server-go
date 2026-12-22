// switch.js —— 功能开关：全服函数门开关的读数与开关（world echo `gm switch`，无目标玩家）。
// 两块：九阴志阶段（函数门 22 / 33——开到哪一章，带「第 N 章已完成 / 进行到第 N 章」条件的
// 任务就放到哪一章）与活动 / 玩法开关（函数门 27，名字取客户端字表 desc_switch_<号>）。都是
// 进程级热值、全服即时生效、不落盘，world 重启回各自 env。读数每次重取（别的操作员 / telnet
// 也会改），动作完成即重读；不进全局轮询。
(function () {
  "use strict";
  const { h, icon, btn, card, table, setKids } = UI;

  // 一章在阶段下的状态徽标（S.jyzChapterState）
  const STATE_BADGE = { done: ["ok", S.JYZ_STATE_CN.done], progress: ["accent", S.JYZ_STATE_CN.progress], none: ["idle", S.JYZ_STATE_CN.none] };
  const badgeOf = (pair) => h("span", { class: "badge " + pair[0] }, [h("i", { class: "dot" }), pair[1]]);

  Pages.switch = {
    title: "功能开关",
    desc: "九阴志阶段与活动开关（world echo gm switch 热值，重启回 env）",
    icon: "power",
    mount(view) {
      const root = h("div", { class: "page" });
      view.appendChild(root);

      const banner = h("div");
      let seq = 0; // 最新一次全量读数请求序：迟到的旧读数不作数
      let busy = false; // 有动作在途：不叠加
      // 读数取不到时的错误条（带重试）
      const errLine = (text) => h("div", { class: "ratio-err" }, [icon("circle-alert", "sm"), "读不到功能开关：" + text, " ", h("span", { class: "link", onClick: () => load() }, ["重试"])]);

      async function load() {
        const my = ++seq;
        await S.loadSwitches();
        if (my === seq) render();
      }
      // act 发一条命令并回显；resolve true = 成功（调用方据此重读）
      async function act(promise, what) {
        try {
          const lines = await promise;
          UI.setOp("✔ " + ((lines && lines[0]) || what));
          return true;
        } catch (e) {
          UI.toast((e && e.message) || String(e), "error", "功能开关");
          return false;
        }
      }

      /* ---- 九阴志阶段（gm switch jyz） ---- */
      const jyzLine = h("div", { class: "toolbar", style: "flex-wrap:wrap;min-height:24px" });
      const jyzT = table([{ title: "章" }, { title: "名称" }, { title: "状态" }, { title: "开启条件" }, { title: "完成结果" }, { title: "函数门任务" }, { title: "设为当前阶段" }]);
      // setStage 全服阶段改为：<章号>（前 N−1 章已完成、第 N 章进行中）/ all（章数 + 1：全部
      // 完成）/ default（0 / -1：回缺省）。全服生效，先确认。
      async function setStage(how) {
        const d = S.switches;
        if (!d || !d.jyz || busy) return;
        const j = d.jyz;
        const nameOf = (n) => {
          const ch = d.chapters.find((c) => c.index === n);
          return ch && ch.name ? " " + ch.name : "";
        };
        let stage, active, title, message;
        if (how === "all") {
          [stage, active] = [j.total + 1, 0];
          title = "九阴志开到全部完成";
          message = "阶段 " + (j.total + 1) + "：" + j.total + " 章全部完成（人物面板宝箱锁到宝箱表末档）。";
        } else if (how === "default") {
          [stage, active] = [0, -1];
          title = "九阴志阶段回缺省";
          message = "清掉 GM 设的阶段，回到 env NINEYIN_JYZ_STAGE（没设＝world 缺省阶段）。";
        } else {
          [stage, active] = [how, how];
          title = "九阴志开到第 " + how + " 章" + nameOf(how);
          message = "前 " + (how - 1) + " 章已完成、第 " + how + " 章" + nameOf(how) + "进行中：带「第 N 章已完成 / 进行到第 N 章」条件的任务随之放出或收回。";
        }
        const ok = await UI.confirm({ title, message: message + "在线玩家的任务标记即时重判、人物面板宝箱锁跟着阶段走。进程级、不落盘。", tone: "primary", okText: "确定" });
        if (!ok) return;
        busy = true;
        const done = await act(S.setJyzStage(stage, active), title);
        busy = false;
        if (done) {
          UI.toast(title, "ok", "九阴志阶段");
          await load();
        }
      }
      const jyzCard = card({ title: "九阴志阶段", icon: "scroll", sub: "gm switch jyz · 函数门 22 / 33", actions: [
        btn("全部完成", { icon: "check", sm: true, onClick: () => setStage("all") }),
        btn("回缺省", { icon: "rotate", sm: true, onClick: () => setStage("default") }),
        btn("刷新", { icon: "refresh", sm: true, onClick: () => load() }),
      ], body: h("div", {}, [
        jyzLine,
        jyzT.el,
        h("div", { class: "hint", style: "margin-top:10px" }, ["阶段 N＝前 N−1 章已完成、第 N 章进行中（进行中的章也可不开）。带「第 N 章已完成 / 进行到第 N 章」函数门条件的任务随之放出来，「函数门任务」列是任务目录里带这一章条件的任务数。改动对全服在线玩家即时生效；进程级、不落盘，world 重启回 env NINEYIN_JYZ_STAGE（缺省 4）。"]),
      ]) }).el;

      /* ---- 活动开关（gm switch open / close） ---- */
      const f = { q: "", onlyOpen: false, onlyGated: false };
      const q = h("input", { class: "inp", placeholder: "筛选：开关号 / 名称", style: "width:240px", "aria-label": "筛选开关", autocomplete: "off" });
      q.addEventListener("input", () => { f.q = q.value; render(); });
      const chipBox = h("div", { class: "toolbar", style: "gap:6px" });
      const stat = h("span", { class: "dim mono", style: "font-size:11px" });
      const swT = table([{ title: "开关" }, { title: "号" }, { title: "名称" }, { title: "函数门任务" }]);
      // toggle 开 / 关一个开关：点开关或整行；在途时不叠加
      async function toggle(r) {
        if (busy) return;
        busy = true;
        const done = await act(S.setSwitch(r.id, !r.open), (r.open ? "关闭 " : "打开 ") + r.id);
        busy = false;
        if (done) {
          UI.toast((r.open ? "已关闭：" : "已打开：") + (r.name || r.id), "ok", "功能开关");
          await load();
        }
      }
      // closeAll 全关：不可批量撤销（只能一个个开回去），先确认
      async function closeAll() {
        const n = (S.switches && S.switches.switches.filter((r) => r.open).length) || 0;
        if (!n || busy) return;
        const ok = await UI.confirm({ title: "关闭全部功能开关", message: "当前开着 " + n + " 个开关，全部关掉：带这些开关条件的任务对全服在线玩家立即收回。只能逐个开回去。", tone: "danger", okText: "全部关闭" });
        if (!ok) return;
        busy = true;
        const done = await act(S.closeAllSwitches(), "关闭全部开关");
        busy = false;
        if (done) {
          UI.toast("已关闭 " + n + " 个开关", "ok", "功能开关");
          await load();
        }
      }
      const swCard = card({ title: "活动 / 玩法开关", icon: "power", sub: "gm switch open / close · 函数门 27", actions: [
        btn("全部关闭", { icon: "x", sm: true, cls: "btn-danger", onClick: closeAll }),
        btn("刷新", { icon: "refresh", sm: true, onClick: () => load() }),
      ], body: h("div", {}, [
        h("div", { class: "toolbar", style: "flex-wrap:wrap" }, [q, chipBox, h("span", { class: "grow" }), stat]),
        swT.el,
        h("div", { class: "hint", style: "margin-top:10px" }, ["开关名取客户端字表 desc_switch_<号>（desc.idres 为主，desc2 / desc3 / interface 补缺；没登的只列号）。开了哪个，接取 / 提交条件里带它的任务才放出来——「函数门任务」为 0 的开关在本服任务目录里没有条件引用（多只关客户端界面 / 兑换，本服未接）。进程级、不落盘，world 重启回 env NINEYIN_ACTIVITY_SWITCHES（缺省全关）。"]),
      ]) }).el;

      root.append(banner, jyzCard, swCard);

      function render() {
        banner.replaceChildren(S.switchesError ? errLine(S.switchesError) : "");
        const d = S.switches;
        if (!d) {
          const text = S.switchesError ? "没有取到功能开关" : "读取中…";
          jyzLine.replaceChildren(h("span", { class: "dim" }, [text]));
          jyzT.setRows([UI.emptyRow(7, text, "scroll")]);
          chipBox.replaceChildren();
          stat.textContent = "";
          swT.setRows([UI.emptyRow(4, text, "power")]);
          return;
        }

        /* 九阴志 */
        const j = d.jyz || { total: 0, stage: 0, active: 0, setStage: 0, setActive: -1, env: "", emitted: 0 };
        const hot = j.setStage !== 0 || j.setActive !== -1;
        setKids(jyzLine,
          h("span", { class: "dim" }, ["当前"]),
          h("span", { style: "font-weight:600", title: "全服当前阶段" }, [S.jyzStageLabel(j, d.chapters)]),
          hot ? h("span", { class: "badge accent", style: "margin-left:6px" }, [h("i", { class: "dot" }), "GM 设值"]) : null,
          UI.chip("下发", j.emitted + " 章"),
          h("span", { class: "dim", style: "font-size:12px" }, [j.env ? "env NINEYIN_JYZ_STAGE=" + j.env : "env NINEYIN_JYZ_STAGE 未设（走 world 缺省）"]),
        );
        jyzT.setRows(d.chapters.length ? d.chapters.map((ch) => {
          const st = S.jyzChapterState(ch, j);
          return h("tr", { title: "sow_chapter_" + ch.index + "：开启条件 " + ch.events + " 条 / 完成结果 " + ch.results + " 条" }, [
            h("td", { class: "num" }, ["第 " + ch.index + " 章"]),
            h("td", {}, [h("b", {}, [ch.name || "（文案档没登）"])]),
            h("td", {}, [badgeOf(STATE_BADGE[st])]),
            h("td", { class: "num" }, [String(ch.events)]),
            h("td", { class: "num" }, [String(ch.results)]),
            h("td", { class: "num" + (ch.tasks ? "" : " dim") }, [String(ch.tasks)]),
            h("td", {}, [btn(st === "progress" ? "进行中" : st === "done" ? "回到这一章" : "开到这一章", {
              sm: true,
              cls: st === "progress" ? "btn-ghost" : st === "done" ? "" : "btn-primary",
              disabled: st === "progress",
              title: st === "progress" ? "全服现在就在这一阶段" : "全服阶段改为第 " + ch.index + " 章进行中（前 " + (ch.index - 1) + " 章已完成）",
              onClick: st === "progress" ? null : () => setStage(ch.index),
            })]),
          ]);
        }) : [UI.emptyRow(7, "（没有九阴志章节）", "scroll")]);

        /* 活动开关 */
        const all = d.switches, open = all.filter((r) => r.open).length, gated = all.filter((r) => r.tasks > 0).length;
        chipBox.replaceChildren(
          UI.chip("全部", all.length, () => { f.onlyOpen = f.onlyGated = false; render(); }, !f.onlyOpen && !f.onlyGated),
          UI.chip("已开", open, () => { f.onlyOpen = true; f.onlyGated = false; render(); }, f.onlyOpen),
          UI.chip("带任务条件", gated, () => { f.onlyGated = true; f.onlyOpen = false; render(); }, f.onlyGated),
        );
        const rows = S.filterSwitchRows(all, f);
        stat.textContent = "显示 " + rows.length + " / " + all.length;
        swT.setRows(rows.length ? rows.map((r) => h("tr", {
          class: "clickable",
          title: r.open ? "点击关闭 " + r.id : "点击打开 " + r.id,
          onClick: () => toggle(r),
        }, [
          h("td", {}, [h("span", { class: "switch-row" }, [h("span", { class: "switch" + (r.open ? " on" : ""), "aria-label": "开关 " + r.id })])]), // .switch 是弹性子项才有尺寸：套一层 switch-row
          h("td", { class: "mono" }, [r.id]),
          h("td", { class: r.name ? "wrap" : "dim" }, [r.name || "（字表没登）"]),
          h("td", { class: "num" + (r.tasks ? "" : " dim"), title: r.tasks ? "任务目录里带这个开关条件的任务" : "本服任务目录里没有带这个开关条件的任务" }, [String(r.tasks)]),
        ])) : [UI.emptyRow(4, all.length ? "（没有匹配的开关）" : "（字表与任务条件里都没有开关）", "power")]);
      }

      render();
      load();
      return { refresh: () => {} }; // 读数按需重取（动作完成 / 手点刷新），不进全局轮询
    },
  };
})();
