"""Rebuild fixed-tick scientific figures from audited complete measurements."""
from pathlib import Path
import argparse,csv,hashlib,json,math,statistics
import matplotlib
matplotlib.use('Agg')
import matplotlib.pyplot as plt
from matplotlib.ticker import FixedLocator
p=argparse.ArgumentParser();p.add_argument('--data',required=True);p.add_argument('--output',required=True);args=p.parse_args()
B=Path(args.data);out=Path(args.output);out.mkdir(parents=True,exist_ok=True)
summary=json.loads((B/'summary.json').read_text());audit=json.loads((B/'audit.json').read_text())
assert summary['status']=='measured'and summary['cleaned']and summary['repetitions']==50
assert audit['status']=='passed'and audit['summary_sha256']==hashlib.sha256((B/'summary.json').read_bytes()).hexdigest()
runs=summary['runs'];assert len(runs)==100
names=['2d-perception','3d-perception','perception-fusion','tracking','prediction','localization','planning','control']
paths=[['2d-perception','perception-fusion','tracking','prediction','planning','control'],['3d-perception','perception-fusion','tracking','prediction','planning','control'],['localization','planning','control']]
sources=[p[0]for p in paths];references={}
for v in [1,2]:
 timing={t['metadata']['name']:t['spec']['timing']for t in json.loads((B/f'task-inputs-v{v}.json').read_text())};ref={}
 for path in paths:
  H=math.lcm(*(timing[n]['periodUs']for n in path));Tc=timing['control']['periodUs'];values=[]
  for k in range(H//Tc):
   read=k*Tc;write=read+timing['control']['wcetUs']
   for n in path[-2::-1]:
    t=timing[n];assert t['wcetUs']==t['wcrtUs'];read=((read-t['wcetUs'])//t['periodUs'])*t['periodUs']
   values.append(write-read)
  ref[path[0]]=max(values)
 references[str(v)]=ref
rows=[]
for r in runs:
 for chain,s in enumerate(sources,1):
  for stage,m in r['metrics'][s].items():
   version=2 if stage in ['dynamic','static']else 1;z=references[str(version)][s]
   rows.append({'chain':chain,'source':s,'repeat':r['repeat'],'mode':r['mode'],'stage':stage,'version':version,'max_us':m['max_us'],'reference_us':z,'normalized':m['max_us']/z,'samples':m['samples']})
with(out/'normalized-observations.csv').open('w',newline='')as f:
 w=csv.DictWriter(f,fieldnames=rows[0]);w.writeheader();w.writerows(rows)
plt.rcParams.update({'font.family':'serif','font.serif':['DejaVu Serif'],'font.size':7.5,'axes.labelsize':7.5,'legend.fontsize':7.2,'pdf.fonttype':42,'axes.linewidth':.7})
colors = {'vanilla': '#21668e', 'proposed': '#ba252f'}
labels = {'vanilla': 'K3s vanilla', 'proposed': 'CPKube'}
def subset(chain,mode,stage='before'):return [r for r in rows if r['chain']==chain and r['mode']==mode and r['stage']==stage]
def export(fig,name):
 fig.savefig(out/(name+'.pdf'));fig.savefig(out/(name+'.png'),dpi=300);plt.close(fig)

fig, axes = plt.subplots(1, 3, figsize=(3.4, 1.58), sharex=True, sharey=True)
fig.subplots_adjust(left=.155, right=.98, top=.82, bottom=.29, wspace=.19)
points = [r['normalized'] for r in rows if r['stage'] in ('before', 'after')]
lo = max(0, min(points) - .06)
hi = max(1.06, max(points) + .05)
for chain, ax in enumerate(axes, 1):
    ax.plot([lo, hi], [lo, hi], c='#888888', ls=(0, (3, 2)), lw=.7, zorder=1)
    ax.set(xlim=(lo, hi), ylim=(lo, hi), aspect='equal', adjustable='box')
    ax.xaxis.set_major_locator(FixedLocator([.4, .7, 1]))
    ax.yaxis.set_major_locator(FixedLocator([.4, .7, 1]))
    ax.tick_params(length=2, pad=2)
    ax.grid(c='#e7e7e7', lw=.45)
    for mode in ('vanilla', 'proposed'):
        before = {r['repeat']: r['normalized'] for r in subset(chain, mode)}
        after = {r['repeat']: r['normalized'] for r in subset(chain, mode, 'after')}
        assert len(before) == 50 and before.keys() == after.keys()
        ax.scatter(
            list(before.values()), [after[repeat] for repeat in before],
            s=8, facecolors='none' if mode == 'vanilla' else colors[mode],
            edgecolors=colors[mode], marker='o' if mode == 'vanilla' else 'D',
            linewidths=.55, alpha=.75, label=labels[mode], zorder=3,
        )
    ax.plot(1, 1, '+', c='#333333', ms=5, mew=.8, zorder=4)
    ax.set_xlabel(f'({chr(96 + chain)}) $\\Psi_{chain}$', labelpad=2)
fig.text(.567, .02, 'Before Planning kill', ha='center', va='bottom')
fig.text(.026, .555, 'After recovery', rotation=90, ha='center', va='center')
fig.legend(*axes[0].get_legend_handles_labels(), loc='upper center',
           bbox_to_anchor=(.57, 1), ncol=2, frameon=False)
export(fig, 'planning-kill-scatter')

fig, ax = plt.subplots(figsize=(3.4, 1.65))
fig.subplots_adjust(left=.17, right=.98, top=.79, bottom=.16)
ax.axhline(1, c='#777777', ls=(0, (3, 2)), lw=.75, zorder=1)
barstats = {}
series = [
    (-.24, 'before', 'Before (v1)', '#cbd2d9', ''),
    (0, 'dynamic', 'Recalculated (v2)', colors['proposed'], ''),
    (.24, 'static', 'Frozen (v2)', '#70869b', '//'),
]
for offset, stage, label, color, hatch in series:
    values = [[r['normalized'] for r in subset(chain, 'proposed', stage)] for chain in (1, 2)]
    assert all(len(samples) == 50 for samples in values)
    summaries = [{'median': statistics.median(v), 'min': min(v), 'max': max(v)} for v in values]
    medians = [s['median'] for s in summaries]
    errors = [[s['median'] - s['min'] for s in summaries],
              [s['max'] - s['median'] for s in summaries]]
    ax.bar([i + offset for i in (1, 2)], medians, .22, color=color,
           edgecolor='#444444', linewidth=.45, hatch=hatch, label=label,
           yerr=errors, error_kw={'lw': .7, 'capsize': 2}, zorder=2)
    barstats[stage] = summaries
ax.set(xlim=(.43, 2.57), ylim=(0, 1.07), ylabel='Normalized max. age',
       xticks=[1, 2], xticklabels=[r'$\Psi_1$', r'$\Psi_2$'], yticks=[0, .5, 1])
ax.tick_params(length=2, pad=2)
ax.grid(axis='y', c='#e8e8e8', lw=.5)
fig.legend(*ax.get_legend_handles_labels(), loc='upper center', bbox_to_anchor=(.52, 1),
           ncol=3, frameon=False, columnspacing=.9, handlelength=1.3, handletextpad=.4)
export(fig, 'update-age-bars')
stats={'n_per_condition':50,'reference_us':references,'summary_sha256':audit['summary_sha256'],'bar_statistics':barstats,'chains':{}}
for chain,s in enumerate(sources,1):
 stats['chains'][s]={}
 for mode in ['vanilla','proposed']:
  stats['chains'][s][mode]={}
  for stage in ['before','after']+(['dynamic','static']if mode=='proposed'else[]):
   rr=subset(chain,mode,stage);v=[r['max_us']for r in rr];stats['chains'][s][mode][stage]={'min_us':min(v),'median_us':statistics.median(v),'max_us':max(v)}
(out/'evaluation-statistics.json').write_text(json.dumps(stats,indent=2)+'\n')
values=', '.join(f'{references["1"][s]/1000:.3f}'for s in sources)
(out/'evaluation-reference.tex').write_text('% Generated from audited fixed-tick inputs.\nThe v1 WCET-model reference values $(Z_1,Z_2,Z_3)$ are $('+values+')$ ms.\n')
def texfile(name,text):(out/name).write_text('% Generated from audited fixed-tick measurements.\n'+text+'\n')
rr = stats['chains']
def spans(mode, stage):
    return [rr[source][mode][stage]['max_us'] - rr[source][mode][stage]['min_us']
            for source in sources]

def milliseconds(values, digits):
    return '(' + ', '.join(f'{value / 1000:.{digits}f}' for value in values) + ')'

before_vanilla = spans('vanilla', 'before')
before_proposed = spans('proposed', 'before')
after_proposed = spans('proposed', 'after')
minimum_proposed = min(r['max_us'] for r in subset(3, 'proposed'))
lower_vanilla = sum(r['max_us'] < minimum_proposed for r in subset(3, 'vanilla'))
texfile(
    'kill-results.tex',
    f'Across $(\\Psi_1,\\Psi_2,\\Psi_3)$, the horizontal spans before the kill are '
    f'${milliseconds(before_vanilla, 1)}$ ms for K3s vanilla and at most '
    f'{max(before_proposed)}~$\\mu$s for CPKube. '
    'After recovery, K3s vanilla points lie on both sides of $y=x$. '
    f'CPKube vertical spans remain within {max(after_proposed)}~$\\mu$s. '
    f'For $\\Psi_3$, {lower_vanilla} of 50 K3s vanilla deployments has a lower pre-kill '
    'maximum than all CPKube deployments.',
)
afterdyn=[rr[s]['proposed']['dynamic']['median_us']/1000 for s in sources];aftersta=[rr[s]['proposed']['static']['median_us']/1000 for s in sources]
gain=[100*(st-dy)/st for st,dy in zip(aftersta,afterdyn)]
text='For $(\\Psi_1,\\Psi_2)$, the median v2 window maxima are $('+', '.join(f'{v:.3f}'for v in afterdyn[:2])+')$ ms with recalculated phases and $('+', '.join(f'{v:.3f}'for v in aftersta[:2])+')$ ms with frozen phases, reductions of '
text+=f'{gain[0]:.1f}\\% and {gain[1]:.1f}\\%, respectively.'
handoffs=audit.get('update_handoffs',{})
if handoffs and all(handoffs['static/'+edge]['latest_released_unfinished']==handoffs['static/'+edge]['samples']and handoffs['dynamic/'+edge]['latest_released_unfinished']==0 for edge in ['perception-fusion->tracking','prediction->planning']):
 text+=' Timing logs show that frozen phases make both updated-stage consumers read an older output, whereas recalculated phases make the latest released job available before READ.'
texfile('update-results.tex',text)
print(json.dumps(stats,indent=2))
