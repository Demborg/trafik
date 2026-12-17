<script lang="ts">
  import { EINK_HEIGHT, EINK_WIDTH, renderEinkDisplay } from '../lib/einkRenderer'
  import type { RenderState } from '../lib/types'

  interface Props {
    renderState: RenderState
  }

  let { renderState }: Props = $props()
  let canvas: HTMLCanvasElement | undefined = $state()

  $effect(() => {
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    renderEinkDisplay(ctx, renderState)
  })
</script>

<div class="bezel">
  <canvas bind:this={canvas} width={EINK_WIDTH} height={EINK_HEIGHT}></canvas>
</div>

<style>
  .bezel {
    background: #1d1d1c;
    padding: 12px;
    border-radius: 10px;
    box-shadow: 0 10px 28px rgba(0, 0, 0, 0.14);
    width: 100%;
    box-sizing: border-box;
  }

  canvas {
    display: block;
    width: 100%;
    height: auto;
    aspect-ratio: 800 / 480;
    border-radius: 2px;
  }
</style>
