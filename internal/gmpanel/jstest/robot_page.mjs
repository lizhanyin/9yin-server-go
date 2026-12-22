// robot_page.mjs —— 「机器人」页（GM 工具组里的独立页面）逻辑回归（由 Go
// 测试 jstest_test.go TestRobotPageJS 在 Node 可用时调起）：最小假 DOM + fetch 桩，真跑
// pages/robot.js 的 mount(view)。
//
//   - 挂页即读 gm robot（无目标玩家）；两张卡（在线 / 离线）：总数、随机分布、逐图表格（图 /
//     类别 / 打工 / 每图数量 / 生效 / 在场）、卡头的目标 / 总数 / 在场与差额提示；
//   - 设总数 → gm robot online|offline total N（world 按总数随机分摊到各图）；随机分布 →
//     gm robot online|offline random；都重读全量；
//   - 手工改某图 → gm robot online|offline set <图> N → 重读全量；总数不变、其余图按比例
//     让出 / 补上；0＝撤出计划；
//   - 没有打工站位的图离线填不了（输入框与按钮禁用）；
//   - 按配置上线 / 全部下场 / 清空配置：后两个走确认框（gm robot start | stop | clear）；
//   - 读不到给原因（旧版 world 的用法行 / world 不可达 + 重试 / 冷启动空应答补一趟）；
//   - 行解析纯函数 parseRobotLines；参数校验。
//
// 命令行方言与 world（botfarm.go）逐字对得上。环境变量：
//
//	GM_JS_APP=<目录>      含 api.js / ui.js / data.js / shared.js / pages/*.js（从嵌入资源拷出）
//
// 断言不过即未捕获异常退出非零；通过打印 "all assertions passed"。
import { El, installContext } from "./fakedom.mjs";
import { makeWorld, settle, dialogButton, fail } from "./gmharness.mjs";

const appDir = process.env.GM_JS_APP;
if (!appDir) {
  throw new Error("GM_JS_APP 未设置");
}

const eq = (a, b, msg) => {
  const x = JSON.stringify(a), y = JSON.stringify(b);
  if (x !== y) throw new Error((msg || "不相等") + "\n  actual:   " + x + "\n  expected: " + y);
};
const ok = (cond, msg) => { if (!cond) throw new Error(msg); };

// robotWorld() world 应答桩：cfg 两类机器人的配置（总数 / 每图计划）、live 在场数、on 开关。
// 数量口径同 botfarm.go：总数为准、按图随机分摊（桩里权重不摇＝按底权重均摊；离线以打工数
// 为底）、手工改图总数不变其余按比例让出 / 补上、生效数只在计划之和超总数时才缩。行方言同
// gmRobotDump。
const SCENES = [["city01", "燕京", "主城", 4], ["city02", "苏州", "主城", 4], ["school01", "锦衣卫", "门派", 8], ["school29", "秘境.山鬼地窟", "门派", 0]];
const jobsOf = (r) => (SCENES.find((s) => s[0] === r) || [0, 0, 0, 0])[3];
const sum = (m) => Object.values(m).reduce((a, b) => a + b, 0);
// apportion 同 botFarmApportion：最大余数法，平手按图序。
const apportion = (w, target) => {
  const keys = SCENES.map((s) => s[0]).filter((r) => w[r] > 0), total = sum(w);
  if (!total || target <= 0) return {};
  const out = {}, rest = [];
  let got = 0;
  for (const k of keys) {
    const v = (w[k] * target) / total;
    out[k] = Math.floor(v);
    got += out[k];
    rest.push([k, v - Math.floor(v)]);
  }
  rest.sort((a, b) => b[1] - a[1]);
  for (let i = 0; got < target; i++, got++) out[rest[i][0]]++;
  return out;
};
// eff 同 botFarmEffective：计划之和超总数才缩。
const eff = (g) => apportion(g.maps, Math.min(g.total, sum(g.maps)));
// split 同 botFarmResplit（权重不摇）：总数 0＝计划清空；离线只分给有打工站位的图。
const split = (kind, g) => {
  const base = {};
  for (const [r] of SCENES) base[r] = kind === "offline" ? jobsOf(r) : 1;
  g.maps = g.total > 0 ? apportion(base, g.total) : {};
};
// setMap 同 botFarmSetMap：总数不动，其余图按比例让出 / 补上；0＝撤出；不小于总数＝全给它；
// 总数 0 时把总数定成 N。
const setMap = (g, r, n) => {
  const rest = {};
  for (const [k, v] of Object.entries(g.maps)) if (k !== r) rest[k] = v;
  if (n <= 0) {
    g.maps = g.total > 0 && sum(rest) > 0 ? apportion(rest, g.total) : rest;
  } else if (g.total <= 0) {
    g.total = n;
    g.maps = { [r]: n };
  } else {
    g.maps = { [r]: Math.min(n, g.total), ...apportion(rest, g.total - n) };
  }
};
function robotWorld() {
  const w = makeWorld();
  const zero = () => ({ online: { total: 0, maps: {} }, offline: { total: 0, maps: {} } });
  w.cfg = { online: { total: 50, maps: { city01: 30 } }, offline: { total: 0, maps: {} } };
  w.live = { online: { city01: 28 }, offline: {} };
  w.on = true;
  w.personas = 31925; // 计数头「人物」尾段；null＝旧版 world 不带
  w.dumpError = "";
  w.emptyOnce = false;
  const dump = () => {
    const oe = eff(w.cfg.online), fe = eff(w.cfg.offline);
    const live = (k, r) => w.live[k][r] || 0;
    return ["robot: 在线 目标 " + sum(oe) + "（封顶 " + w.cfg.online.total + "）在场 " + sum(w.live.online) +
      "；离线 目标 " + sum(fe) + "（封顶 " + w.cfg.offline.total + "）在场 " + sum(w.live.offline) + "；开关 " + (w.on ? "开" : "停") +
      (w.personas === null ? "" : "；人物 " + w.personas)]
      .concat(SCENES.map(([r, name, cat, jobs]) => "scene|" + [r, name, cat, jobs, w.cfg.online.maps[r] || 0, oe[r] || 0, live("online", r),
        w.cfg.offline.maps[r] || 0, fe[r] || 0, live("offline", r)].join("|")));
  };
  w.answer = (line) => {
    if (line === "gm robot") {
      if (w.emptyOnce) {
        w.emptyOnce = false;
        return [];
      }
      return w.dumpError ? [w.dumpError] : dump();
    }
    let m = /^gm robot (online|offline) total (\d+)$/.exec(line);
    if (m) {
      w.cfg[m[1]].total = Number(m[2]);
      split(m[1], w.cfg[m[1]]);
      return dump();
    }
    m = /^gm robot (online|offline) random$/.exec(line);
    if (m) {
      split(m[1], w.cfg[m[1]]);
      return dump();
    }
    m = /^gm robot (online|offline) set ([a-z]\w*) (\d+)$/.exec(line);
    if (m) {
      if (m[1] === "offline" && jobsOf(m[2]) === 0) {
        return ["gm robot: offline set " + m[2] + " " + m[3] + "：这张图没有打工站位，投不了离线机器人"];
      }
      setMap(w.cfg[m[1]], m[2], Number(m[3]));
      return dump();
    }
    if (line === "gm robot start") {
      w.on = true;
      return dump();
    }
    if (line === "gm robot stop") {
      w.on = false;
      w.live = { online: {}, offline: {} };
      return dump();
    }
    if (line === "gm robot clear") {
      w.cfg = zero();
      return dump();
    }
    return ["ok"];
  };
  return w;
}

async function mountPage(world) {
  const ctx = installContext(appDir, { fetch: world.fetch });
  const view = new El("div");
  const inst = ctx.Pages.robot.mount(view);
  await settle(80);
  return { ctx, view, inst };
}

const cards = (view) => view.collect("SECTION"); // 在线卡 / 离线卡 / 启停卡
const tables = (view) => view.collect("TABLE");
const bodyRows = (table) => table.collect("TR").slice(1);
const cells = (tr) => tr.children;
const rowInput = (tr) => tr.querySelectorAll("input")[0];
const rowBtn = (tr) => tr.querySelectorAll("button")[0];
const rowByResource = (table, resource) => bodyRows(table).find((tr) => tr.textContent.includes(resource));
const statText = (card) => {
  const bar = card.collect("DIV").find((d) => d._class === "toolbar" && d.textContent.includes("随机分布"));
  return bar.children.at(-1).textContent;
};
const cardTotal = (card) => card.collect("INPUT")[0];
const cardButton = (card, text) => card.collect("BUTTON").find((b) => b.textContent === text);
const barButton = (view, text) => cards(view).at(-1).collect("BUTTON").find((b) => b.textContent === text);
const banner = (view) => view.children[0].children[0].textContent; // 页根的首块：错误条
const toastMsg = (ctx) => ctx.document.getElementById("toasts").children.at(-1).find((n) => n._class === "m").textContent;
const posted = (w) => { const p = w.posted.slice(); w.posted.length = 0; return p; };
// rowVals 一张表各行的 [每图数量输入, 生效, 在场]
const rowVals = (table, off) => bodyRows(table).map((tr) => { const c = cells(tr); return [rowInput(tr).value, c[c.length - 2].textContent, c[c.length - 1].textContent]; });

/* ================= 一、行解析纯函数与参数校验 ================= */
{
  const { S } = installContext(appDir, { fetch: async () => fail() });
  eq(S.parseRobotLines(["usage: gm robot [online|offline total <N> | …]"]), null, "旧版 world 的用法行：没有计数头");
  eq(S.parseRobotLines(["echo 127.0.0.1:15001 不可达"]), null, "面板的错误文本不成读数");
  eq(S.parseRobotLines([]), null, "空应答");
  const d = S.parseRobotLines([
    "robot: 在线 目标 30（封顶 50）在场 28；离线 目标 0（封顶 0）在场 0；开关 开",
    ">scene|city01|燕京|主城|4|30|30|28|0|0|0",
    ">scene|school01|锦衣卫|门派|8|x|0|0|0|0|0", // 目标不是数：按 0 仍成行
    ">scene|city02|苏州|主城|4|0|0|0|0|0", // 少一列：不成行
    ">end",
  ]);
  eq(d, {
    online: { target: 30, cap: 50, live: 28 }, offline: { target: 0, cap: 0, live: 0 }, on: true, personas: 0,
    scenes: [
      { resource: "city01", name: "燕京", category: "主城", jobs: 4, onlineTarget: 30, onlineEffective: 30, onlineLive: 28, offlineTarget: 0, offlineEffective: 0, offlineLive: 0 },
      { resource: "school01", name: "锦衣卫", category: "门派", jobs: 8, onlineTarget: 0, onlineEffective: 0, onlineLive: 0, offlineTarget: 0, offlineEffective: 0, offlineLive: 0 },
    ],
  }, "计数头 + 图行（少列的不成行）");
  const off = S.parseRobotLines(["robot: 在线 目标 0（封顶 0）在场 0；离线 目标 0（封顶 0）在场 0；开关 停"]);
  eq([off.on, off.personas], [false, 0], "开关位；没有「人物」尾段（旧版 world）按 0"); 
  eq(S.parseRobotLines(["robot: 在线 目标 0（封顶 0）在场 0；离线 目标 0（封顶 0）在场 0；开关 停；人物 31925"]).personas, 31925, "「人物」尾段＝人物数据条数");
  const rejects = (promise, re) => promise.then(() => { throw new Error("应拒绝"); }, (e) => ok(re.test(e.message), "拒绝原因不对：" + e.message));
  await rejects(S.setRobotTotal("bots", 1), /online \/ offline/);
  await rejects(S.setRobotTotal("online", -1), /非负整数/);
  await rejects(S.setRobotTotal("online", "1.5"), /非负整数/);
  await rejects(S.randomRobot("bots"), /online \/ offline/);
  await rejects(S.setRobotScene("offline", "city 01", 3), /resource/);
  await rejects(S.setRobotScene("offline", "city01;rm", 3), /resource/);
}

/* ================= 二、挂页：两张卡、设总数、随机分布、手工改图 ================= */
{
  const w = robotWorld();
  const { ctx, view } = await mountPage(w);
  eq(posted(w), ["gm robot"], "挂页首读 gm robot（无目标玩家）");
  eq(banner(view), "", "读到了：没有错误条");
  const [onCard, offCard, barCard] = cards(view);
  ok(onCard && offCard && barCard, "三张卡：在线 / 离线 / 启停");
  ok(barCard.textContent.includes("人物数据31925"), "启停卡：人物数据条数：" + barCard.textContent);
  ok(!!cardButton(onCard, "随机分布") && !!cardButton(offCard, "随机分布"), "两张卡各有「随机分布」");
  const [onT, offT] = tables(view);
  eq(bodyRows(onT).map((tr) => cells(tr).slice(0, 2).map((td) => td.textContent)), [
    ["燕京city01", "主城"], ["苏州city02", "主城"], ["锦衣卫school01", "门派"], ["秘境.山鬼地窟school29", "门派"],
  ], "在线表：图（中文名 + resource）/ 类别，主城在前");
  eq(rowVals(onT), [["30", "30", "28"], ["", "0", "0"], ["", "0", "0"], ["", "0", "0"]], "在线表：每图数量（输入）/ 生效 / 在场");
  eq(cardTotal(onCard).value, "50", "在线卡的总数框回显总数");
  ok(statText(onCard).includes("目标30") && statText(onCard).includes("总数50") && statText(onCard).includes("在场28"), "在线卡头：目标 / 总数 / 在场：" + statText(onCard));
  ok(statText(onCard).includes("不足总数 20"), "各图之和不足总数（旧口径留下的配置）：提示差额");
  eq(bodyRows(offT).map((tr) => [cells(tr)[2].textContent, cells(tr)[3].textContent, cells(tr)[4].textContent, cells(tr)[5].textContent]),
    [["4", "设", "0", "0"], ["4", "设", "0", "0"], ["8", "设", "0", "0"], ["0", "设", "0", "0"]], "离线表多一列打工数");

  /* ---- 设总数：gm robot online total N → world 按总数随机分摊 → 重读 ---- */
  cardTotal(onCard).value = "40";
  cardButton(onCard, "设总数").click();
  await settle();
  eq(posted(w), ["gm robot online total 40", "gm robot"], "设总数 → 重读全量");
  eq(toastMsg(ctx), "在线机器人总数 = 40，已随机分布到各图", "回显");
  eq(rowVals(onT), [["10", "10", "28"], ["10", "10", "0"], ["10", "10", "0"], ["10", "10", "0"]], "各图之和＝总数（桩里权重不摇＝均摊）");
  ok(statText(onCard).includes("目标40") && statText(onCard).includes("总数40") && !statText(onCard).includes("超过总数") && !statText(onCard).includes("不足总数"), "卡头：目标＝总数、没有差额提示：" + statText(onCard));

  /* ---- 随机分布：gm robot online random → 重读 ---- */
  cardTotal(onCard).value = "40";
  cardButton(onCard, "随机分布").click();
  await settle();
  eq(posted(w), ["gm robot online random", "gm robot"], "随机分布 → 重读全量");
  eq(toastMsg(ctx), "在线机器人已按当前总数重新随机分布", "回显");

  /* ---- 手工改某图：gm robot online set <图> <N> → 重读；总数不变，其余图按比例让出 ---- */
  const suzhou = rowByResource(onT, "city02");
  rowInput(suzhou).value = "20";
  rowBtn(suzhou).click();
  await settle();
  eq(posted(w), ["gm robot online set city02 20", "gm robot"], "设某图 → 重读全量");
  eq(toastMsg(ctx), "苏州：20（online，总数不变、其余图按比例让出 / 补上）", "回显");
  eq(rowVals(onT).map((r) => r.slice(0, 2)), [["7", "7"], ["20", "20"], ["7", "7"], ["6", "6"]], "剩下的 20 按原值 10:10:10 分给其余三张图（余数给图序在前的）");
  ok(statText(onCard).includes("目标40") && statText(onCard).includes("总数40") && !statText(onCard).includes("超过总数"), "手工改图后各图之和仍是总数：" + statText(onCard));
  // 0 ＝ 撤出计划，其余补上
  rowInput(suzhou).value = "";
  rowBtn(suzhou).click();
  await settle();
  eq(posted(w), ["gm robot online set city02 0", "gm robot"], "空＝撤");
  eq(rowVals(onT).map((r) => r.slice(0, 2)), [["14", "14"], ["", "0"], ["14", "14"], ["12", "12"]], "撤出后其余三张按原值 7:7:6 分满 40");

  /* ---- 离线：没有打工站位的图填不了；总数 0 时设某图＝把总数定成它；设总数只分给有打工站位的图 ---- */
  const grotto = rowByResource(offT, "school29");
  ok("disabled" in rowInput(grotto).attrs && "disabled" in rowBtn(grotto).attrs, "打工 0 的图：输入框与按钮禁用");
  rowBtn(grotto).click();
  await settle();
  eq(posted(w), [], "禁用的行不发命令");
  const jinyiwei = rowByResource(offT, "school01");
  rowInput(jinyiwei).value = "5";
  rowBtn(jinyiwei).click();
  await settle();
  eq(posted(w), ["gm robot offline set school01 5", "gm robot"], "设离线某图");
  eq(rowVals(offT).map((r) => r.slice(0, 2)), [["", "0"], ["", "0"], ["5", "5"], ["", "0"]], "总数 0 时设某图 5：总数定成 5、只投这一张");
  cardTotal(offCard).value = "5";
  cardButton(offCard, "设总数").click();
  await settle();
  eq(posted(w), ["gm robot offline total 5", "gm robot"], "设离线总数");
  eq(rowVals(offT).map((r) => r.slice(0, 2)), [["1", "1"], ["1", "1"], ["3", "3"], ["", "0"]], "按打工数 4:4:8 分 5（余数给小数部分大的）；打工 0 的图不分");

  /* ---- 没提交的输入不被重读冲掉 ---- */
  rowInput(rowByResource(onT, "city01")).value = "12";
  const poll = ctx.__timers.intervals.at(-1); // 页内定时重读（假 setInterval 不自动触发，手动跑）
  eq(poll.ms, 5000, "页内 5 秒重读一次");
  posted(w);
  poll.fn();
  await settle();
  eq(posted(w), ["gm robot"], "定时重读在场数");
  eq(rowInput(rowByResource(onT, "city01")).value, "12", "改了没点「设」的输入框不被重画冲掉");
  rowInput(rowByResource(onT, "city01")).value = "14"; // 还原，后面的用例从干净状态起
  posted(w);

  /* ---- 焦点在某行的输入框里（刚点进去还没打字）：不重画，不然输入框被换掉、焦点丢 ---- */
  const focusedRow = rowByResource(onT, "city02");
  ctx.document.activeElement = rowInput(focusedRow);
  poll.fn();
  await settle();
  eq(posted(w), ["gm robot"], "定时重读照常");
  ok(rowByResource(onT, "city02") === focusedRow && rowInput(focusedRow).value === "", "焦点在表格的输入框里：这张卡不重画");
  ctx.document.activeElement = null;
  poll.fn();
  await settle();
  ok(rowByResource(onT, "city02") !== focusedRow, "焦点离开：恢复重画");
  posted(w);

  /* ---- 启停 / 清空 ---- */
  barButton(view, "全部下场").click();
  await settle();
  ok(!!dialogButton(ctx, "全部下场") && ctx.document.getElementById("dlg-root").textContent.includes("当前在场 28"), "全部下场先弹确认框、点明在场数");
  eq(posted(w).filter((line) => line !== "gm robot"), [], "确认前不发命令");
  dialogButton(ctx, "全部下场").click();
  await settle();
  eq(posted(w).slice(0, 2), ["gm robot stop", "gm robot"], "全部下场 → 重读");
  eq(toastMsg(ctx), "机器人已全部下场", "回显");
  ok(statText(onCard).includes("开关关着"), "卡头标开关关着");
  ok(barButton(view, "全部下场").disabled === true && barButton(view, "按配置上线").disabled === false, "已停：「全部下场」禁用、「按配置上线」可点");
  barButton(view, "按配置上线").click();
  await settle();
  eq(posted(w).slice(0, 2), ["gm robot start", "gm robot"], "按配置上线（不用确认）");
  barButton(view, "清空配置").click();
  await settle();
  dialogButton(ctx, "清空").click();
  await settle();
  eq(posted(w).slice(0, 2), ["gm robot clear", "gm robot"], "清空配置");
  eq(cardTotal(onCard).value, "0", "总数清零");
  eq(rowVals(onT).map((r) => r[1]), ["0", "0", "0", "0"], "生效全 0");
}

/* ================= 三、读不到给原因 ================= */
{
  // 旧版 world：裸命令回用法行
  let w = robotWorld();
  w.dumpError = "usage: gm robot [online|offline total <N> | …]";
  let ui = await mountPage(w);
  ok(banner(ui.view).includes("world 不认 gm robot（旧版 world，需重编 world）"), "旧版 world：提示重编");
  ok(bodyRows(tables(ui.view)[0]).length === 1 && bodyRows(tables(ui.view)[0])[0].textContent.includes("没有取到机器人读数"), "在线表空态给原因");
  ok(bodyRows(tables(ui.view)[1]).length === 1 && bodyRows(tables(ui.view)[1])[0].textContent.includes("没有取到机器人读数"), "离线表空态给原因");

  // 没有人物数据（尾段 0 或旧版 world 不带）：启停卡标「没有人物数据」
  w = robotWorld();
  w.personas = null;
  ui = await mountPage(w);
  ok(cards(ui.view).at(-1).textContent.includes("没有人物数据"), "没有「人物」尾段：标没有人物数据");

  // world 不可达：错误条带原因，可重试
  w = robotWorld();
  w.rawError = "echo 127.0.0.1:15001 不可达";
  ui = await mountPage(w);
  ok(banner(ui.view).includes("echo 127.0.0.1:15001 不可达"), "world 不可达：错误条给原因");
  w.rawError = null;
  ui.view.children[0].find((n) => n._class === "link").click();
  await settle();
  eq(posted(w), ["gm robot", "gm robot"], "重试重读");
  eq(bodyRows(tables(ui.view)[0]).length, 4, "重试后表出来了");

  // 冷启动：头一条空应答自动补一趟
  w = robotWorld();
  w.emptyOnce = true;
  ui = await mountPage(w);
  eq(posted(w), ["gm robot", "gm robot"], "空应答补一趟");
  eq(bodyRows(tables(ui.view)[1]).length, 4, "补到了");

  // 页面不进全局轮询
  ui.inst.refresh();
  eq(posted(w), [], "refresh 不重读");
}

console.log("all assertions passed");
