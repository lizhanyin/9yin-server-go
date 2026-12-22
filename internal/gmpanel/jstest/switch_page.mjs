// switch_page.mjs —— 「功能开关」页（GM 工具组里的独立页面）逻辑回归（由 Go 测试
// jstest_test.go TestSwitchPageJS 在 Node 可用时调起）：最小假 DOM + fetch 桩，真跑
// pages/switch.js 的 mount(view)。
//
//   - 挂页即读 gm switch（无目标玩家）；九阴志阶段表（章名 / 状态 / 开启条件 / 完成结果 /
//     函数门任务数 / 按钮三种）与当前阶段摘要；GM 设值的热值标；
//   - 活动开关表（开关 / 号 / 名字 / 任务数；字表没登的只列号）；点行开 / 关 →
//     gm switch open|close <号> → 重读全量；
//   - 筛选：关键字（号 / 名）、全部 / 已开 / 带任务条件；
//   - 设阶段：确认框 → gm switch jyz stage N active N；全部完成 / 回缺省；取消不发；
//   - 全部关闭：确认框 → gm switch close *；
//   - 读不到给原因（旧版 world 的用法行 / world 不可达 + 重试 / 冷启动空应答补一趟）；
//   - 行解析纯函数 parseSwitchLines / jyzChapterState / jyzStageLabel / filterSwitchRows。
//
// 命令行方言与 world（gmswitch.go）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/*.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { El, installContext } from "./fakedom.mjs";
import { makeWorld, settle, byPlaceholder, dialogButton, fail } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

// switchWorld() world 应答桩：w.jyz 全服阶段（setStage / setActive 是 GM 设值，0 / -1＝没设）、
// w.switches 开关行（world 行序＝号数值升序在前）。dumpError 非空 = gm switch 只回这一行
//（旧版 world 的用法行）；emptyOnce 置真后下一条 gm switch 回空（冷启动首行赶不上面板的
// 行间空闲窗口）。行方言同 gmswitch.go gmSwitchDump。
function switchWorld() {
  const w = makeWorld();
  w.jyz = { stage: 4, active: 4, setStage: 0, setActive: -1, env: "" };
  w.switches = [
    { id: "26", open: false, tasks: 0, name: "泰山封武胜负彩开关" },
    { id: "1037", open: true, tasks: 3, name: "篝火大会" },
    { id: "1368", open: false, tasks: 12, name: "巫墟门派开关" },
    { id: "2835", open: true, tasks: 0, name: "势力门派武技投放开关" },
    { id: "buzhidao", open: false, tasks: 1, name: "" },
  ];
  w.dumpError = "";
  w.emptyOnce = false;
  const CHAPTERS = [["二内", 3, 4, 2], ["三内", 6, 4, 3], ["镇派", 7, 3, 1], ["四内", 6, 5, 0], ["六品装备", 4, 2, 0], ["五内", 7, 7, 0], ["新门派", 5, 13, 0], ["六内", 4, 3, 0]];
  const emitted = () => Math.max(0, Math.min(8, w.jyz.active ? w.jyz.stage : w.jyz.stage - 1));
  const dump = () => {
    const open = w.switches.filter((s) => s.open).length;
    const gated = w.switches.filter((s) => s.tasks > 0).length;
    return ["gm switch: 开关 " + w.switches.length + " 个（开 " + open + "，带任务条件的 " + gated + "）；九阴志 8 章，阶段 " + w.jyz.stage,
      "jyz|8|" + [w.jyz.stage, w.jyz.active, w.jyz.setStage, w.jyz.setActive].join("|") + "|" + w.jyz.env + "|" + emitted()]
      .concat(CHAPTERS.map(([name, events, results, tasks], i) => "chapter|" + (i + 1) + "|" + [name, events, results, tasks].join("|")))
      .concat(w.switches.map((s) => "switch|" + [s.id, s.open ? 1 : 0, s.tasks, s.name].join("|")));
  };
  w.answer = (line) => {
    if (line === "gm switch") {
      if (w.emptyOnce) {
        w.emptyOnce = false;
        return [];
      }
      return w.dumpError ? [w.dumpError] : dump();
    }
    let m = /^gm switch (open|close) ([\w.-]+)$/.exec(line);
    if (m) {
      let s = w.switches.find((x) => x.id === m[2]);
      if (!s) w.switches.push(s = { id: m[2], open: false, tasks: 0, name: "" });
      s.open = m[1] === "open";
      return ["gm switch " + m[1] + " " + m[2] + "：现在开着 [" + w.switches.filter((x) => x.open).map((x) => x.id).sort().join(" ") + "]"];
    }
    if (line === "gm switch close *") {
      w.switches.forEach((s) => (s.open = false));
      return ["gm switch close *：现在开着 []"];
    }
    m = /^gm switch jyz stage (-?\d+) active (-?\d+)$/.exec(line);
    if (m) {
      [w.jyz.setStage, w.jyz.setActive] = [Number(m[1]), Number(m[2])];
      w.jyz.stage = w.jyz.setStage > 0 ? w.jyz.setStage : 4;
      w.jyz.active = w.jyz.setActive === -1 ? w.jyz.stage : w.jyz.setActive;
      return ["gm switch jyz: 目录 8 章；阶段 " + w.jyz.stage + "（设 " + w.jyz.setStage + "，env 未设，419 发 " + Math.min(w.jyz.stage, 6) + "）进行中章 " + w.jyz.active + "（设 " + w.jyz.setActive + "）；下发 " + emitted() + " 章"];
    }
    return ["ok"];
  };
  return w;
}

async function mountPage(world) {
  const ctx = installContext(appDir, { fetch: world.fetch });
  const view = new El("div");
  const inst = ctx.Pages.switch.mount(view);
  await settle(80);
  return { ctx, view, inst };
}

// 页内两张表：九阴志章节表 / 活动开关表
const tables = (view) => view.collect("TABLE");
const bodyRows = (table) => table.collect("TR").slice(1);
const rowText = (tr) => tr.children.map((td) => td.textContent).join("|");
const rowBtn = (tr) => tr.find((n) => n.tagName === "BUTTON");
const switchOn = (tr) => tr.children[0].children[0].children[0]._class === "switch on"; // 格 → switch-row → 开关
const chips = (view) => view.collect("SPAN").filter((n) => n._class.split(" ").includes("chip"));
const chipText = (c) => c.textContent;
const jyzLabel = (view) => view.collect("SPAN").find((n) => n.attrs.title === "全服当前阶段").textContent; // 阶段摘要
const hasHot = (view) => view.collect("SPAN").some((n) => n._class === "badge accent" && n.textContent === "GM 设值"); // 章节表的「进行中」徽标同色，按文字认
const stat = (view) => view.collect("SPAN").find((n) => (n.textContent || "").startsWith("显示 ")).textContent;
const banner = (view) => view.children[0].children[0].textContent; // 页根的首块：错误条
const toastMsg = (ctx) => ctx.document.getElementById("toasts").children.at(-1).find((n) => n._class === "m").textContent;
const posted = (w) => { const p = w.posted.slice(); w.posted.length = 0; return p; };

/* ================= 一、行解析纯函数 ================= */
{
  const { S } = installContext(appDir, { fetch: async () => fail() });
  eq(S.parseSwitchLines(["usage: gm switch [list | open <号>… | close <号>…|* | jyz …]"]), null, "旧版 world 的用法行：没有计数头");
  eq(S.parseSwitchLines(["echo 127.0.0.1:15001 不可达"]), null, "面板的错误文本不成读数");
  eq(S.parseSwitchLines([]), null, "空应答");
  const d = S.parseSwitchLines([
    "gm switch: 开关 2 个（开 1，带任务条件的 1）；九阴志 8 章，阶段 4",
    "jyz|8|4|4|0|-1||4",
    ">chapter|1|二内|3|4|2",
    ">chapter|8|六内|4|3|0",
    ">switch|1037|1|3|篝火大会",
    ">switch|buzhidao|0|0|",
    ">switch|bad|1|x|任务数不是数", // 任务数不是数：按 0 仍成行
    ">switch|x|2|1|开位不是 0/1", // 开位非法：不成行
    ">switch|9|1|1", // 少一列：不成行
    ">jyz|8|4", // 少列：不成行
    ">end",
  ]);
  eq(d.jyz, { total: 8, stage: 4, active: 4, setStage: 0, setActive: -1, env: "", emitted: 4 }, "jyz 行：生效值在前、设值在后");
  eq(d.chapters, [{ index: 1, name: "二内", events: 3, results: 4, tasks: 2 }, { index: 8, name: "六内", events: 4, results: 3, tasks: 0 }], "章节行（行序不变）");
  eq(d.switches, [
    { id: "1037", open: true, tasks: 3, name: "篝火大会" },
    { id: "buzhidao", open: false, tasks: 0, name: "" },
    { id: "bad", open: true, tasks: 0, name: "任务数不是数" },
  ], "开关行：名在末列；开位非法 / 少列的不成行");
  const j = { stage: 4, active: 4 };
  eq([1, 4, 5].map((index) => S.jyzChapterState({ index }, j)), ["done", "progress", "none"], "阶段 4 进行中：前三章已完成、第四章进行中、往后未开启");
  eq(S.jyzChapterState({ index: 4 }, { stage: 4, active: 0 }), "none", "进行中的章没开：状态 0");
  eq(S.jyzChapterState({ index: 8 }, { stage: 9, active: 0 }), "done", "全部完成：末章已完成");
  eq(S.jyzStageLabel({ stage: 4, active: 4, total: 8 }, [{ index: 4, name: "四内" }]), "第 4 章 四内进行中", "阶段摘要：进行中");
  ok(S.jyzStageLabel({ stage: 5, active: 0, total: 8 }, [{ index: 5, name: "六品装备" }]) === "第 5 章 六品装备未开启", "阶段摘要：没开启");
  ok(S.jyzStageLabel({ stage: 9, active: 0, total: 8 }, []) === "全部完成", "阶段摘要：全部完成");
  const rows = d.switches.concat([{ id: "7", open: false, tasks: 1, name: "巫墟武技" }]);
  eq(S.filterSwitchRows(rows, {}).length, 4, "不筛：全留");
  eq(S.filterSwitchRows(rows, { q: "武技" }).map((r) => r.id), ["7"], "关键字匹配名字");
  eq(S.filterSwitchRows(rows, { q: "1037" }).map((r) => r.id), ["1037"], "关键字匹配号");
  eq(S.filterSwitchRows(rows, { onlyOpen: true }).map((r) => r.id), ["1037", "bad"], "只看已开");
  eq(S.filterSwitchRows(rows, { onlyGated: true }).map((r) => r.id), ["1037", "7"], "只看带任务条件的");
  eq(S.filterSwitchRows(rows, { q: "武技", onlyOpen: true }), [], "筛选可叠加");
  await S.setSwitch("1 2", true).then(() => { throw new Error("开关号带空白应拒绝"); }, (e) => ok(/开关号/.test(e.message), "开关号带空白：拒绝发送"));
}

/* ================= 二、挂页：首读与两张表 ================= */
{
  const w = switchWorld();
  const { ctx, view } = await mountPage(w);
  eq(posted(w), ["gm switch"], "挂页首读 gm switch（无目标玩家）");
  eq(banner(view), "", "读到了：没有错误条");
  const [jyzT, swT] = tables(view);
  ok(jyzT && swT, "两张表：九阴志章节表 + 活动开关表");
  eq(bodyRows(jyzT).map(rowText), [
    "第 1 章|二内|已完成|3|4|2|回到这一章",
    "第 2 章|三内|已完成|6|4|3|回到这一章",
    "第 3 章|镇派|已完成|7|3|1|回到这一章",
    "第 4 章|四内|进行中|6|5|0|进行中",
    "第 5 章|六品装备|未开启|4|2|0|开到这一章",
    "第 6 章|五内|未开启|7|7|0|开到这一章",
    "第 7 章|新门派|未开启|5|13|0|开到这一章",
    "第 8 章|六内|未开启|4|3|0|开到这一章",
  ], "章节表：缺省阶段 4——前三章已完成、第四章进行中（按钮禁用）、往后未开启");
  ok("disabled" in rowBtn(bodyRows(jyzT)[3]).attrs && !rowBtn(bodyRows(jyzT)[3]).listeners.click, "进行中那一章：按钮禁用、不挂点击");
  eq(jyzLabel(view), "第 4 章 四内进行中", "当前阶段摘要");
  ok(!hasHot(view), "没设过：没有热值标");
  eq(chips(view).map(chipText).slice(0, 1), ["下发4 章"], "阶段行：下发章数");
  eq(bodyRows(swT).map(rowText), [
    "|26|泰山封武胜负彩开关|0",
    "|1037|篝火大会|3",
    "|1368|巫墟门派开关|12",
    "|2835|势力门派武技投放开关|0",
    "|buzhidao|（字表没登）|1",
  ], "开关表：开关（无文字）/ 号 / 名字 / 任务数（字表没登的只列号）");
  eq(bodyRows(swT).map(switchOn), [false, true, false, true, false], "开关状态");
  eq(chips(view).map(chipText).slice(1), ["全部5", "已开2", "带任务条件3"], "筛选片：全部 / 已开 / 带任务条件各几个");
  ok(chips(view)[1]._class.includes(" on"), "缺省选「全部」");
  eq(stat(view), "显示 5 / 5", "显示计数");

  /* ---- 点行开关：gm switch open / close → 重读 ---- */
  bodyRows(swT)[2].fire("click");
  await settle();
  eq(posted(w), ["gm switch open 1368", "gm switch"], "点没开的行：open → 重读全量");
  eq(toastMsg(ctx), "已打开：巫墟门派开关", "回显开关名");
  eq(bodyRows(swT).map(switchOn), [false, true, true, true, false], "1368 开了");
  eq(chips(view).map(chipText).slice(1), ["全部5", "已开3", "带任务条件3"], "已开数跟着变");
  bodyRows(swT)[1].fire("click");
  await settle();
  eq(posted(w), ["gm switch close 1037", "gm switch"], "点开着的行：close → 重读全量");
  eq(toastMsg(ctx), "已关闭：篝火大会", "回显开关名");
  eq(bodyRows(swT).map(switchOn), [false, false, true, true, false], "1037 关了");

  /* ---- 筛选 ---- */
  const q = byPlaceholder(view, "筛选");
  ok(!!q, "筛选框");
  q.value = "武技";
  q.fire("input");
  eq(bodyRows(swT).map(rowText), ["|2835|势力门派武技投放开关|0"], "关键字匹配名字（不发命令）");
  eq(stat(view), "显示 1 / 5", "显示计数跟着筛选");
  eq(posted(w), [], "筛选纯前端");
  q.value = "1037";
  q.fire("input");
  eq(bodyRows(swT).map(rowText), ["|1037|篝火大会|3"], "关键字匹配号");
  q.value = "";
  q.fire("input");
  chips(view)[2].fire("click");
  eq(bodyRows(swT).map(switchOn), [true, true], "「已开」：只留开着的");
  ok(chips(view)[2]._class.includes(" on") && !chips(view)[1]._class.includes(" on"), "选中的片高亮");
  chips(view)[3].fire("click");
  eq(bodyRows(swT).map(rowText), ["|1037|篝火大会|3", "|1368|巫墟门派开关|12", "|buzhidao|（字表没登）|1"], "「带任务条件」：只留任务条件里带的");
  chips(view)[1].fire("click");
  eq(bodyRows(swT).length, 5, "回「全部」");

  /* ---- 设阶段：确认框 → gm switch jyz stage N active N ---- */
  rowBtn(bodyRows(jyzT)[5]).fire("click"); // 第 6 章 五内
  await settle();
  const confirmBtn = dialogButton(ctx, "确定");
  ok(!!confirmBtn, "设阶段先弹确认框");
  ok(ctx.document.getElementById("dlg-root").textContent.includes("前 5 章已完成、第 6 章 五内进行中"), "确认框说明改到哪");
  eq(posted(w), [], "确认前不发命令");
  confirmBtn.click();
  await settle();
  eq(posted(w), ["gm switch jyz stage 6 active 6", "gm switch"], "确定：设阶段 + 重读全量");
  eq(toastMsg(ctx), "九阴志开到第 6 章 五内", "回显");
  eq(bodyRows(jyzT).map(rowText).slice(4, 7), [
    "第 5 章|六品装备|已完成|4|2|0|回到这一章",
    "第 6 章|五内|进行中|7|7|0|进行中",
    "第 7 章|新门派|未开启|5|13|0|开到这一章",
  ], "章节状态跟着新阶段");
  eq(jyzLabel(view), "第 6 章 五内进行中", "阶段摘要跟着变");
  ok(hasHot(view), "GM 设过值：热值标");
  // 取消不发
  rowBtn(bodyRows(jyzT)[6]).fire("click");
  await settle();
  dialogButton(ctx, "取消").click();
  await settle();
  eq(posted(w), [], "取消：不发命令");
  // 全部完成 / 回缺省
  view.collect("BUTTON").find((b) => b.textContent === "全部完成").click();
  await settle();
  dialogButton(ctx, "确定").click();
  await settle();
  eq(posted(w), ["gm switch jyz stage 9 active 0", "gm switch"], "全部完成：阶段＝章数 + 1、没有进行中的章");
  eq(jyzLabel(view), "全部完成", "阶段摘要：全部完成");
  ok(bodyRows(jyzT).every((tr) => rowText(tr).split("|")[2] === "已完成"), "八章全部已完成");
  view.collect("BUTTON").find((b) => b.textContent === "回缺省").click();
  await settle();
  dialogButton(ctx, "确定").click();
  await settle();
  eq(posted(w), ["gm switch jyz stage 0 active -1", "gm switch"], "回缺省：0 / -1");
  eq(jyzLabel(view), "第 4 章 四内进行中", "回到缺省 4");
  ok(!hasHot(view), "回缺省后没有热值标");

  /* ---- 全部关闭：确认框 → gm switch close * ---- */
  view.collect("BUTTON").find((b) => b.textContent === "全部关闭").click();
  await settle();
  ok(ctx.document.getElementById("dlg-root").textContent.includes("当前开着 2 个开关"), "确认框点明开着几个");
  eq(posted(w), [], "确认前不发命令");
  dialogButton(ctx, "全部关闭").click();
  await settle();
  eq(posted(w), ["gm switch close *", "gm switch"], "全部关闭");
  ok(bodyRows(swT).every((tr) => !switchOn(tr)), "全关");
  eq(chips(view).map(chipText).slice(1), ["全部5", "已开0", "带任务条件3"], "已开 0");
}

/* ================= 三、读不到给原因 ================= */
{
  // 旧版 world：裸命令回用法行
  let w = switchWorld();
  w.dumpError = "usage: gm switch list | open <开关号> | close <开关号>";
  let ui = await mountPage(w);
  ok(banner(ui.view).includes("world 不认 gm switch 全量读数（旧版 world，需重编 world）"), "旧版 world：提示重编");
  ok(bodyRows(tables(ui.view)[0]).length === 1 && rowText(bodyRows(tables(ui.view)[0])[0]).includes("没有取到功能开关"), "章节表空态给原因");
  ok(bodyRows(tables(ui.view)[1]).length === 1 && rowText(bodyRows(tables(ui.view)[1])[0]).includes("没有取到功能开关"), "开关表空态给原因");

  // world 不可达：错误条带原因，可重试
  w = switchWorld();
  w.rawError = "echo 127.0.0.1:15001 不可达";
  ui = await mountPage(w);
  ok(banner(ui.view).includes("echo 127.0.0.1:15001 不可达"), "world 不可达：错误条给原因");
  w.rawError = null;
  const retry = ui.view.children[0].find((n) => n._class === "link"); // 页根里找
  ok(!!retry, "错误条带「重试」");
  retry.click();
  await settle();
  eq(posted(w), ["gm switch", "gm switch"], "重试重读");
  eq(bodyRows(tables(ui.view)[1]).length, 5, "重试后开关表出来了");

  // 冷启动：头一条空应答自动补一趟
  w = switchWorld();
  w.emptyOnce = true;
  ui = await mountPage(w);
  eq(posted(w), ["gm switch", "gm switch"], "空应答补一趟");
  eq(bodyRows(tables(ui.view)[1]).length, 5, "补到了");

  // 页面不进全局轮询
  ui.inst.refresh();
  eq(posted(w), [], "refresh 不重读");
}

console.log("all assertions passed");
