'use strict';

const form = document.getElementById('simulation-form');
const steps = form.elements.namedItem('steps');
const seed = form.elements.namedItem('seed');
const initialPrice = form.elements.namedItem('initialPrice');
const runButton = document.getElementById('run-button');
const cancelButton = document.getElementById('cancel-button');
const runStatus = document.getElementById('run-status');
const runError = document.getElementById('run-error');

const countsFormat = new Intl.NumberFormat();
const horizonFormat = new Intl.NumberFormat(undefined, { maximumFractionDigits: 3 });
const percentFormat = new Intl.NumberFormat(undefined, { style: 'percent', maximumFractionDigits: 2 });
const axisFormat = new Intl.NumberFormat(undefined, { style: 'percent', maximumSignificantDigits: 3 });
const boundFormat = new Intl.NumberFormat(undefined, { style: 'percent', maximumSignificantDigits: 7 });
const exactBoundFormat = new Intl.NumberFormat(undefined, { style: 'percent', maximumSignificantDigits: 17 });
const exponentialFormat = new Intl.NumberFormat(undefined, { style: 'percent', notation: 'scientific', maximumSignificantDigits: 3 });

const backendNotes = {
  auto: 'Let the engine choose the backend.',
  cpu: 'Run on the local CPU.',
  cuda: 'Run through the native CUDA runner.',
};

let activeRun = null;

function formatPercent(value, formatter = percentFormat) {
  const magnitude = Math.abs(value);
  if (magnitude >= 1000 || (magnitude > 0 && magnitude < 0.00001)) {
    return exponentialFormat.format(value);
  }
  return formatter.format(value === 0 ? 0 : value);
}

function updateHorizon() {
  const years = steps.valueAsNumber / 252;
  document.getElementById('horizon').textContent = steps.validity.valid
    ? `${horizonFormat.format(years)} ${years === 1 ? 'year' : 'years'} at 252 steps per year`
    : '252 steps per year';
}

function validateSeed() {
  const value = seed.value.replace(/^0+(?=[0-9])/, '');
  const max = '18446744073709551615';
  const tooLarge = value.length > max.length || (value.length === max.length && value > max);
  seed.setCustomValidity(tooLarge ? `Enter a whole number from 0 to ${max}.` : '');
  return value;
}

function validatePrice() {
  initialPrice.setCustomValidity(initialPrice.valueAsNumber === 0 ? 'Enter a price greater than zero.' : '');
}

function setRunning(running) {
  runButton.disabled = running;
  runButton.textContent = running ? 'Running…' : 'Run simulation';
  if (!running && document.activeElement === cancelButton) {
    runButton.focus();
  }
  cancelButton.hidden = !running;
  runStatus.toggleAttribute('data-running', running);
}

function intervalLabel(lower, upper) {
  const start = formatPercent(lower, boundFormat);
  const end = formatPercent(upper, boundFormat);
  if (start === end) {
    return `${exactBoundFormat.format(lower)} to ${exactBoundFormat.format(upper)}`;
  }
  return `${start} to ${end}`;
}

function interpolate(min, max, ratio) {
  return min + (max - min) * ratio;
}

function tick(text) {
  const node = document.createElement('span');
  node.textContent = text;
  return node;
}

function renderHistogram(histogram, scenarios) {
  const { counts, min, max, plotted } = histogram;
  const point = min === max;
  const tallest = Math.max(...counts);
  const target = Math.max(1, tallest / 4);
  const power = 10 ** Math.floor(Math.log10(target));
  const spacing = [1, 2, 5, 10].map((scale) => scale * power).find((step) => step >= target);
  const verticalMax = 4 * spacing;
  const countTicks = Array.from({ length: 5 }, (_, index) => tick(countsFormat.format(verticalMax - index * spacing)));
  document.getElementById('count-ticks').replaceChildren(...countTicks);

  const ticks = point ? [tick(formatPercent(min, axisFormat))] : [
    tick(formatPercent(min, axisFormat)),
    tick(formatPercent(interpolate(min, max, 0.5), axisFormat)),
    tick(formatPercent(max, axisFormat)),
  ];
  if (point) ticks[0].classList.add('point-tick');
  document.getElementById('return-ticks').replaceChildren(...ticks);

  const zeroLine = document.getElementById('zero-line');
  zeroLine.hidden = !(min < 0 && max > 0);
  if (!zeroLine.hidden) zeroLine.style.left = `${(0 - min) / (max - min) * 100}%`;

  const bars = document.getElementById('bars');
  const barNodes = [];
  const rows = [];
  counts.forEach((count, index) => {
    const lower = interpolate(min, max, index / counts.length);
    const upper = index === counts.length - 1 ? max : interpolate(min, max, (index + 1) / counts.length);
    const label = point ? formatPercent(min, boundFormat) : intervalLabel(lower, upper);
    const formattedCount = countsFormat.format(count);

    const bar = document.createElement('div');
    bar.className = 'bar';
    bar.style.height = `${count / verticalMax * 100}%`;
    bar.title = `${label} · ${formattedCount} ${count === 1 ? 'scenario' : 'scenarios'}`;
    barNodes.push(bar);

    const row = document.createElement('tr');
    row.insertCell().textContent = label;
    row.insertCell().textContent = formattedCount;
    rows.push(row);
  });
  bars.classList.toggle('point-mass', point);
  bars.replaceChildren(...barNodes);
  document.getElementById('histogram-rows').replaceChildren(...rows);
  document.getElementById('bin-note').hidden = point;

  const sampleCount = document.getElementById('sample-count');
  const shown = countsFormat.format(plotted);
  sampleCount.textContent = plotted === scenarios
    ? `${shown} plotted`
    : `${shown} of ${countsFormat.format(scenarios)} plotted`;
  sampleCount.hidden = false;

  const chartSummary = document.getElementById('chart-summary');
  chartSummary.textContent = point
    ? `All plotted scenarios ended at ${formatPercent(min, boundFormat)}.`
    : `Observed range ${intervalLabel(min, max)}.`;
  chartSummary.hidden = false;
  document.getElementById('chart-empty').hidden = true;
  document.getElementById('chart').hidden = false;
  document.getElementById('histogram-details').hidden = false;
}

function renderResult(result) {
  renderHistogram(result.histogram, result.scenarios);
  document.getElementById('mean-return').textContent = formatPercent(result.meanReturn);
  document.getElementById('mean-volatility').textContent = formatPercent(result.meanRealizedVolatility);
  document.getElementById('mean-drawdown').textContent = formatPercent(result.meanMaxDrawdown);

  const backend = document.getElementById('result-backend');
  const backendLabels = { 'cpu-splitmix64-v1-boxmuller': 'CPU', cuda: 'CUDA' };
  backend.textContent = backendLabels[result.backend] ?? result.backend;
  backend.title = result.backend;
  document.getElementById('result-scenarios').textContent = `${countsFormat.format(result.scenarios)} ${result.scenarios === 1 ? 'scenario' : 'scenarios'}`;
  document.getElementById('run-meta').hidden = false;
  document.getElementById('results-heading').textContent = 'Latest completed simulation';
}

steps.addEventListener('input', updateHorizon);
seed.addEventListener('input', validateSeed);
initialPrice.addEventListener('input', validatePrice);
form.addEventListener('change', (event) => {
  if (event.target.name === 'backend') {
    document.getElementById('backend-note').textContent = backendNotes[event.target.value];
  }
});

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (activeRun) return;

  const seedValue = validateSeed();
  validatePrice();
  if (!form.reportValidity()) return;

  const fields = form.elements;
  const request = {
    paths: fields.namedItem('paths').valueAsNumber,
    steps: steps.valueAsNumber,
    seed: seedValue,
    initialPrice: initialPrice.valueAsNumber,
    drift: fields.namedItem('drift').valueAsNumber / 100,
    volatility: fields.namedItem('volatility').valueAsNumber / 100,
    backend: fields.namedItem('backend').value,
  };
  const controller = new AbortController();
  activeRun = controller;
  runError.hidden = true;
  runStatus.textContent = 'Simulation in progress.';
  setRunning(true);

  try {
    const response = await fetch('/api/run', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(request),
      signal: controller.signal,
    });
    const result = await response.json().catch(() => null);
    if (activeRun !== controller) return;
    if (!response.ok) {
      throw new Error(result?.error || `Simulation failed (HTTP ${response.status}).`);
    }
    if (!Array.isArray(result?.histogram?.counts) || !result.histogram.counts.length) {
      throw new Error('The local server returned an invalid result.');
    }
    renderResult(result);
    runStatus.textContent = 'Simulation completed.';
  } catch (error) {
    if (activeRun !== controller) return;
    runStatus.textContent = '';
    runError.hidden = false;
    runError.textContent = error instanceof TypeError ? 'Could not reach the local simulation server.' : error.message;
  } finally {
    if (activeRun === controller) {
      activeRun = null;
      setRunning(false);
    }
  }
});

cancelButton.addEventListener('click', () => {
  if (!activeRun) return;
  const controller = activeRun;
  activeRun = null;
  controller.abort();
  runStatus.textContent = 'Simulation canceled.';
  setRunning(false);
});
