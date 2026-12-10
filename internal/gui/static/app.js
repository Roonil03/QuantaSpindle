'use strict';

const form = document.getElementById('simulation-form');
const fields = form.elements;
const steps = fields.namedItem('steps');
const parameterFields = document.getElementById('parameter-fields');
const runButton = document.getElementById('run-button');
const runButtonLabel = document.getElementById('run-button-label');
const cancelButton = document.getElementById('cancel-button');
const runStatus = document.getElementById('run-status');
const runError = document.getElementById('run-error');
const resultNotice = document.getElementById('result-notice');
const workbench = document.getElementById('workbench');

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

const launchMessage = 'Open the full URL printed by QuantaSpindle to run a simulation.';
const sessionToken = readSessionToken();
const maxRunUpdates = 128_000_000;
const maxSeed = '18446744073709551615';
let activeRun = null;
let completedRequest = '';
let runState = 'ready';
let invalidField = null;

runButton.disabled = !sessionToken;
runStatus.textContent = sessionToken ? 'Ready to run.' : launchMessage;
window.addEventListener('hashchange', () => {
  if (window.location.hash.startsWith('#session=')) window.location.reload();
});

function readSessionToken() {
  const storageKey = 'quantaspindle.gui.session';
  const validToken = /^[A-Za-z0-9_-]{43}$/;
  const fragment = window.location.hash;
  if (fragment.startsWith('#session=')) {
    const token = fragment.slice('#session='.length);
    if (!validToken.test(token)) return '';
    try {
      window.sessionStorage.setItem(storageKey, token);
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
    } catch {
      // Keep the launch fragment available for refresh when browser storage is blocked.
    }
    return token;
  }
  try {
    const token = window.sessionStorage.getItem(storageKey);
    if (token && validToken.test(token)) return token;
  } catch {
    // This tab needs the launch URL when browser storage is blocked.
  }
  return '';
}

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

function readRequest() {
  return {
    paths: fields.namedItem('paths').valueAsNumber,
    steps: steps.valueAsNumber,
    seed: fields.namedItem('seed').value.replace(/^0+(?=[0-9])/, ''),
    initialPrice: fields.namedItem('initialPrice').valueAsNumber,
    drift: fields.namedItem('drift').valueAsNumber / 100,
    volatility: fields.namedItem('volatility').valueAsNumber / 100,
    backend: fields.namedItem('backend').value,
  };
}

function validationError(request) {
  const maxPaths = Number(fields.namedItem('paths').max);
  const maxSteps = Number(steps.max);
  const checks = [
    ['paths', Number.isInteger(request.paths) && request.paths >= 1 && request.paths <= maxPaths,
      `Enter a scenario count from 1 to ${countsFormat.format(maxPaths)}.`],
    ['steps', Number.isInteger(request.steps) && request.steps >= 1 && request.steps <= maxSteps,
      `Enter a whole number of time steps from 1 to ${countsFormat.format(maxSteps)}.`],
    ['paths', request.paths * request.steps <= maxRunUpdates,
      `Reduce scenarios or time steps to stay within ${countsFormat.format(maxRunUpdates)} scenario steps.`],
    ['seed', /^[0-9]+$/.test(request.seed) && (request.seed.length < maxSeed.length ||
      (request.seed.length === maxSeed.length && request.seed <= maxSeed)),
      `Enter a whole-number seed from 0 to ${maxSeed}.`],
    ['initialPrice', Number.isFinite(request.initialPrice) && request.initialPrice > 0,
      'Enter an initial price greater than zero.'],
    ['drift', Number.isFinite(request.drift), 'Enter an annual drift percentage.'],
    ['volatility', Number.isFinite(request.volatility) && request.volatility >= 0,
      'Enter an annual volatility percentage of zero or greater.'],
  ];
  return checks.find(([, valid]) => !valid);
}

function clearError() {
  if (invalidField) {
    invalidField.removeAttribute('aria-invalid');
    invalidField.removeAttribute('aria-errormessage');
    invalidField = null;
  }
  runError.hidden = true;
  runError.textContent = '';
}

function showError(message) {
  runError.hidden = false;
  runError.textContent = message;
}

function updateResultContext() {
  let notice = '';
  if (completedRequest) {
    if (runState === 'running') {
      notice = 'Showing the last completed run while the new simulation runs.';
    } else if (runState === 'failed') {
      notice = 'Showing the last completed run. The new simulation failed.';
    } else if (runState === 'canceled') {
      notice = 'Showing the last completed run. The new simulation was canceled.';
    } else if (JSON.stringify(readRequest()) !== completedRequest) {
      notice = 'Inputs edited since the last completed run.';
    }
  }
  resultNotice.textContent = notice;
  resultNotice.hidden = !notice;

  const emptyTitle = document.getElementById('chart-empty-title');
  const emptyNote = document.getElementById('chart-empty-note');
  emptyTitle.textContent = runState === 'running' ? 'Simulation in progress' : 'No results yet';
  emptyNote.textContent = {
    running: 'The distribution appears when the simulation finishes.',
    failed: 'Check the run error and try again.',
    canceled: 'Run another simulation to plot terminal returns.',
  }[runState] ?? 'Run a simulation to plot terminal returns.';
}

function setRunning(running) {
  const moveFocusToCancel = running && form.contains(document.activeElement);
  const restoreRunFocus = !running && document.activeElement === cancelButton;
  parameterFields.disabled = running;
  runButton.disabled = running;
  runButtonLabel.textContent = running ? 'Running…' : 'Run simulation';
  cancelButton.hidden = !running;
  if (running) workbench.setAttribute('data-started', '');
  runStatus.toggleAttribute('data-running', running);
  if (moveFocusToCancel) cancelButton.focus({ preventScroll: true });
  if (restoreRunFocus) runButton.focus({ preventScroll: true });
  updateResultContext();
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

function renderResult(result, request) {
  renderHistogram(result.histogram, result.scenarios);
  document.getElementById('mean-return').textContent = formatPercent(result.meanReturn);
  document.getElementById('mean-volatility').textContent = formatPercent(result.meanRealizedVolatility);
  document.getElementById('mean-drawdown').textContent = formatPercent(result.meanMaxDrawdown);

  const backend = document.getElementById('result-backend');
  const backendLabels = { 'cpu-splitmix64-v1-boxmuller': 'CPU', cuda: 'CUDA' };
  backend.textContent = backendLabels[result.backend] ?? result.backend;
  backend.title = result.backend;
  document.getElementById('result-scenarios').textContent = `${countsFormat.format(result.scenarios)} ${result.scenarios === 1 ? 'scenario' : 'scenarios'}`;
  document.getElementById('result-steps').textContent = `${countsFormat.format(request.steps)} ${request.steps === 1 ? 'step' : 'steps'}`;
  document.getElementById('result-seed').textContent = `Seed ${request.seed}`;
  document.getElementById('run-meta').hidden = false;
}

form.addEventListener('input', (event) => {
  if (event.target === steps) updateHorizon();
  if (event.target.name === 'backend') {
    document.getElementById('backend-note').textContent = backendNotes[event.target.value];
  }
  if (invalidField === event.target || (invalidField === fields.namedItem('paths') && event.target === steps) || runState === 'failed') {
    clearError();
    runState = 'ready';
    runStatus.textContent = 'Ready to run.';
  }
  updateResultContext();
});

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (!sessionToken || activeRun) return;

  clearError();
  const request = readRequest();
  const invalid = validationError(request);
  if (invalid) {
    const [name, , message] = invalid;
    invalidField = fields.namedItem(name);
    invalidField.setAttribute('aria-invalid', 'true');
    invalidField.setAttribute('aria-errormessage', 'run-error');
    runStatus.textContent = '';
    showError(message);
    invalidField.focus();
    return;
  }

  const controller = new AbortController();
  activeRun = controller;
  runState = 'running';
  runStatus.textContent = `Simulation in progress. Running ${countsFormat.format(request.paths)} ${request.paths === 1 ? 'scenario' : 'scenarios'}.`;
  setRunning(true);

  try {
    const response = await fetch('/api/run', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json', Authorization: `Bearer ${sessionToken}` },
      redirect: 'error',
      body: JSON.stringify(request),
      signal: controller.signal,
    });
    const result = await response.json().catch(() => null);
    if (activeRun !== controller) return;
    if (!response.ok) {
      if (response.status === 401) throw new Error(launchMessage);
      throw new Error(response.status === 409
        ? 'A simulation is still running. Wait a moment and try again.'
        : result?.error || `Simulation failed (HTTP ${response.status}).`);
    }
    if (!Array.isArray(result?.histogram?.counts) || !result.histogram.counts.length) {
      throw new Error('The local server returned an invalid result.');
    }
    renderResult(result, request);
    completedRequest = JSON.stringify(request);
    runState = 'complete';
    runStatus.textContent = 'Simulation completed.';
  } catch (error) {
    if (activeRun !== controller) return;
    runState = 'failed';
    runStatus.textContent = '';
    showError(error instanceof TypeError ? 'Could not reach the local simulation server. Check that QuantaSpindle is running and try again.' : error.message);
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
  runState = 'canceled';
  runStatus.textContent = 'Simulation canceled.';
  setRunning(false);
});
