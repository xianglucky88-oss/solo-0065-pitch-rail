// 话筒采集工作线程：把 Float32 帧转成单声道 PCM16，按设备样点顺序回传。
// 主控制器用累计样点数标记每段起点，位置严格对应设备实际采到的样点。
class PitchRecorder extends AudioWorkletProcessor {
  constructor(options) {
    super();
    this.frameSamples = options.processorOptions?.frameSamples ?? 384;
    this.queue = [];
    this.queued = 0;
  }

  push(value) {
    const clamped = Math.max(-1, Math.min(1, value));
    this.queue.push(clamped < 0 ? clamped * 0x8000 : clamped * 0x7fff);
    this.queued++;
  }

  flush() {
    if (this.queued < this.frameSamples) return;
    const samples = Int16Array.from(this.queue.splice(0, this.frameSamples), v => Math.trunc(v));
    this.queued = this.queue.length;
    this.port.postMessage({ samples });
  }

  process(inputs) {
    const input = inputs[0];
    const channel = input[0];
    if (!channel) return true;
    for (let i = 0; i < channel.length; i++) this.push(channel[i]);
    while (this.queued >= this.frameSamples) this.flush();
    return true;
  }
}

registerProcessor('pitch-recorder', PitchRecorder);
