// 冻结时钟：额度页会渲染"更新于 HH:MM:SS"和重置时间，不冻结的话基线每分钟都会失效。
// 必须最先被 import（ESM 按 import 顺序求值），才能早于其它模块取到固定时间。
const FIXED = new Date('2026-01-15T09:41:00+08:00').getTime();
const RealDate = Date;

function FrozenDate(...args) {
  if (args.length === 0) return new RealDate(FIXED);
  return new RealDate(...args);
}
FrozenDate.prototype = RealDate.prototype;
FrozenDate.now = () => FIXED;
FrozenDate.parse = RealDate.parse;
FrozenDate.UTC = RealDate.UTC;
globalThis.Date = FrozenDate;
