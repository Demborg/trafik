<script lang="ts">
  import { EINK_HEIGHT, EINK_WIDTH, LAYOUTS, renderEinkDisplay } from '../lib/einkRenderer'
  import { SCENARIOS } from '../lib/scenarios'
  import type { LayoutId, RenderState, ScaleMode, ScenarioId } from '../lib/types'

  interface Props {
    renderState: RenderState
    layout: LayoutId
    scenario: ScenarioId
    strictOneBit: boolean
    scaleMode: ScaleMode
    onLayoutChange: (id: LayoutId) => void
    onScenarioChange: (id: ScenarioId) => void
    onStrictOneBitChange: (val: boolean) => void
    onScaleModeChange: (mode: ScaleMode) => void
  }

  let {
    renderState,
    layout,
    scenario,
    strictOneBit,
    scaleMode,
    onLayoutChange,
    onScenarioChange,
    onStrictOneBitChange,
    onScaleModeChange,
  }: Props = $props()

  let canvas: HTMLCanvasElement | undefined = $state()

  $effect(() => {
    if (!canvas) return
    const ctx = canvas.getContext('2d', { willReadFrequently: true })
    if (!ctx) return
    renderEinkDisplay(ctx, layout, renderState, strictOneBit)
  })

  const activeLayout = $derived(LAYOUTS.find((l) => l.id === layout) ?? LAYOUTS[0])
</script>

<section class="simulator">
  <div class="toolbar">
    <div class="group">
      <span class="label">Layout</span>
      <div class="pills">
        {#each LAYOUTS as item}
          <button
            class:active={layout === item.id}
            onclick={() => onLayoutChange(item.id)}
          >
            {item.name}
          </button>
        {/each}
      </div>
    </div>

    <div class="group">
      <span class="label">Data</span>
      <div class="pills">
        {#each SCENARIOS as sc}
          <button
            class:active={scenario === sc.id}
            title={sc.description}
            onclick={() => onScenarioChange(sc.id)}
          >
            {sc.label}
          </button>
        {/each}
      </div>
    </div>

    <div class="group view-controls">
      <span class="label">Vy</span>
      <div class="pills">
        <button class:active={scaleMode === 'fit'} onclick={() => onScaleModeChange('fit')}>
          Full
        </button>
        <button class:active={scaleMode === 'actual'} onclick={() => onScaleModeChange('actual')}>
          ~4.26"
        </button>
        <button class:active={scaleMode === 'distance'} onclick={() => onScaleModeChange('distance')}>
          Hall-avstånd
        </button>
      </div>
      <label class="toggle">
        <input
          type="checkbox"
          checked={strictOneBit}
          onchange={(e) => onStrictOneBitChange(e.currentTarget.checked)}
        />
        <span>1-bit e-ink</span>
      </label>
    </div>
  </div>

  <p class="layout-hint">{activeLayout.summary} · 800×480 px (4.26" Waveshare B/W)</p>

  <div class="stage" class:actual={scaleMode === 'actual'} class:distance={scaleMode === 'distance'}>
    <div class="bezel">
      <canvas bind:this={canvas} width={EINK_WIDTH} height={EINK_HEIGHT}></canvas>
    </div>
  </div>
</section>

<style>
  .simulator {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .toolbar {
    display: flex;
    flex-wrap: wrap;
    gap: 0.75rem 1.25rem;
    align-items: center;
    padding: 0.75rem 0.9rem;
    background: #f6f6f4;
    border: 1px solid #e4e3de;
    border-radius: 8px;
  }

  .group {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .label {
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: #777;
    font-weight: 600;
  }

  .pills {
    display: flex;
    gap: 0.3rem;
    flex-wrap: wrap;
  }

  .pills button {
    background: #fff;
    border: 1px solid #d7d6d0;
    border-radius: 5px;
    font-family: inherit;
    font-size: 0.78rem;
    padding: 0.3rem 0.6rem;
    cursor: pointer;
    color: #333;
    transition: background 0.12s, color 0.12s, border-color 0.12s;
  }

  .pills button:hover {
    border-color: #999;
  }

  .pills button.active {
    background: #1a1a1a;
    color: #fff;
    border-color: #1a1a1a;
  }

  .view-controls {
    margin-left: auto;
  }

  .toggle {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.78rem;
    color: #444;
    cursor: pointer;
    user-select: none;
    margin-left: 0.35rem;
  }

  .layout-hint {
    margin: 0;
    font-size: 0.8rem;
    color: #666;
  }

  .stage {
    display: flex;
    justify-content: center;
    align-items: center;
    padding: 1.25rem;
    background: #e9e7e0;
    border-radius: 10px;
    min-height: 260px;
  }

  .bezel {
    background: #1d1d1c;
    padding: 14px;
    border-radius: 10px;
    box-shadow:
      0 14px 36px rgba(0, 0, 0, 0.18),
      inset 0 1px 0 rgba(255, 255, 255, 0.08);
    width: 100%;
    max-width: 828px;
    transition: max-width 0.2s ease;
  }

  .stage.actual .bezel {
    max-width: 400px;
    padding: 10px;
  }

  .stage.distance .bezel {
    max-width: 240px;
    padding: 8px;
  }

  canvas {
    display: block;
    width: 100%;
    height: auto;
    aspect-ratio: 800 / 480;
    border-radius: 2px;
    image-rendering: pixelated;
  }
</style>
