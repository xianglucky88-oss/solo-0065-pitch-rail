export const fields = [{
  key: 'a4',
  label: 'A4 基准频率 (Hz)',
  min: 400,
  max: 480,
  step: 0.1
}, {
  key: 'low',
  label: '最低频率 (Hz，宽音域可填 32.7 / C1)',
  min: 25,
  max: 2000,
  step: 0.1
}, {
  key: 'high',
  label: '最高频率 (Hz)',
  min: 60,
  max: 4000,
  step: 1
}, {
  key: 'threshold',
  label: '最低可信度',
  min: 0.4,
  max: 0.98,
  step: 0.01
}, {
  key: 'hopMs',
  label: '帧间隔 (ms，验收用 40)',
  min: 10,
  max: 40,
  step: 1
}];
