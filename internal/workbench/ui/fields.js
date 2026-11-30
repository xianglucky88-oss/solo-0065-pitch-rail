export const fields = [{
  key: 'a4',
  label: 'A4 基准频率 (Hz)',
  min: 400,
  max: 480,
  step: 0.1
}, {
  key: 'low',
  label: '最低频率 (Hz)',
  min: 55,
  max: 400
}, {
  key: 'high',
  label: '最高频率 (Hz)',
  min: 100,
  max: 1500
}, {
  key: 'threshold',
  label: '最低可信度',
  min: 0.4,
  max: 0.98,
  step: 0.01
}, {
  key: 'hopMs',
  label: '帧间隔 (ms)',
  min: 10,
  max: 40
}];
