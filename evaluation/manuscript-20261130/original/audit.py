"""Verify published CPKube calibration and finite-window age results."""

import csv
import hashlib
import io
import json
import statistics
import zipfile
from pathlib import Path


DATA = Path(__file__).resolve().parent / 'data'
ROOT = DATA.parent.parent


def read(name):
    return json.loads((DATA / name).read_text(encoding='utf-8'))


for manifest, directory in [('sha256.json', DATA), ('measured-source-sha256.json', ROOT)]:
    for name, expected in read(manifest).items():
        actual = hashlib.sha256((directory / name).read_bytes()).hexdigest()
        assert actual == expected, name

for version, tasks in read('calibration/summary.json').items():
    for name, expected in tasks.items():
        with (DATA / 'calibration' / f'{name}-v{version}.csv').open(newline='') as stream:
            jobs = list(csv.DictReader(stream))
        cpu_max = max(int(row['cpu_ns']) for row in jobs)
        assert [int(row['job']) for row in jobs] == list(
            range(expected['first_job'], expected['last_job'] + 1)
        ), (version, name)
        assert len(jobs) == expected['n'], (version, name)
        assert cpu_max == expected['cpu_max_ns'], (version, name)
        assert (105 * cpu_max + 99_999) // 100_000 == expected['c_us'], (version, name)

summary = read('summary.json')
audit = read('audit.json')
trials = summary['runs']
for mode in ('vanilla', 'proposed'):
    assert sorted(run['repeat'] for run in trials if run['mode'] == mode) == list(range(1, 51))

packet_rows = 0
windows = 0
with zipfile.ZipFile(DATA / 'packets.zip') as archive:
    for trial in trials:
        with archive.open(f"{trial['folder']}/packets.csv") as member:
            rows = []
            for packet in csv.DictReader(io.TextIOWrapper(member, encoding='utf-8', newline='')):
                packet_rows += 1
                if packet['kind'] == '3':
                    end = int(packet['completion_us'])
                    age = int(packet['value_us'])
                    assert end - int(packet['arrival_us']) == age, trial['folder']
                    rows.append((packet['source_id'], end, age))
        for source_id, source in trial['source_ids'].items():
            for stage, (start, end) in trial['windows'].items():
                values = [
                    age for sid, completion, age in rows
                    if source_id == sid and start * 1_000_000 <= completion < end * 1_000_000
                ]
                expected = trial['metrics'][source][stage]
                observed = (len(values), max(values), statistics.median(values))
                reference = (expected['samples'], expected['max_us'], expected['median_us'])
                assert observed == reference, (trial['folder'], source, stage)
                windows += 1

assert packet_rows == audit['packet_rows']
print(f'Verified calibration, {len(trials)} trials, {windows} chain windows, and {packet_rows:,} packet rows.')
