"""Rebuild fixed-tick scientific figures from audited complete measurements."""
from pathlib import Path
import argparse,csv,hashlib,json,math,statistics
import matplotlib
matplotlib.use('Agg')
import matplotlib.pyplot as plt
from matplotlib.ticker import MultipleLocator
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
colors={'vanilla':'#2477ad','proposed':'#248447'};markers={'vanilla':'o','proposed':'s'};labels={'vanilla':'K3s vanilla','proposed':'Proposed'}
def subset(chain,mode,stage='before'):return [r for r in rows if r['chain']==chain and r['mode']==mode and r['stage']==stage]
def export(fig,name):
 fig.savefig(out/(name+'.pdf'));fig.savefig(out/(name+'.png'),dpi=300);plt.close(fig)
fig,axes=plt.subplots(3,1,figsize=(3.35,2.35),sharex=True);fig.subplots_adjust(left=.14,right=.97,top=.82,bottom=.22,hspace=.65)
points=[r['normalized']for r in rows if r['stage']=='before'];lo=max(0,min(points)-.07);hi=max(1.05,max(points)+.05)
for chain,ax in enumerate(axes,1):
 ax.set(xlim=(lo,hi),ylim=(-.2,.2),yticks=[])
 for side in ['left','right','top']:ax.spines[side].set_visible(False)
 ax.spines['bottom'].set_position(('data',0));ax.tick_params(axis='x',length=2.5,pad=2,labelbottom=True)
 ax.axvline(1,ymin=.53,ymax=.98,color='#555555',ls=(0,(2,2)),lw=.8,zorder=0);ax.plot(1,0,'+',color='#333333',ms=7,mew=1,zorder=5)
 for mode in ['vanilla','proposed']:
  rr=subset(chain,mode);assert len(rr)==50
  ax.scatter([r['normalized']for r in rr],[0]*50,s=17 if mode=='vanilla'else 23,c=colors[mode],marker=markers[mode],alpha=.55,linewidths=.6,label=labels[mode],clip_on=False,zorder=2 if mode=='vanilla'else 3)
 ax.text(-.09,.52,r'$\Psi_'+str(chain)+'$',transform=ax.transAxes,ha='center',va='center');ax.xaxis.set_major_locator(MultipleLocator(.2))
axes[-1].set_xlabel('Maximum observed age / zero-phase WCET model',labelpad=15)
fig.legend(*axes[0].get_legend_handles_labels(),loc='upper center',bbox_to_anchor=(.53,1),ncol=2,frameon=False)
fig.text(.53,.87,'+  1.0: zero-phase WCET model',ha='center',fontsize=7)
export(fig,'deployment-age-strips')
fig,ax=plt.subplots(figsize=(3.35,3.05));fig.subplots_adjust(left=.18,right=.97,bottom=.18,top=.83)
points=[r['normalized']for r in rows if r['chain']==1 and r['stage']in ['before','after']];lo=max(0,min(points)-.06);hi=max(1.06,max(points)+.05)
ax.plot([lo,hi],[lo,hi],c='#999999',ls=(0,(4,3)),lw=.9,zorder=0);ax.axvline(1,c='#dddddd',lw=.6);ax.axhline(1,c='#dddddd',lw=.6)
for mode in ['vanilla','proposed']:
 b=sorted(subset(1,mode),key=lambda r:r['repeat']);a=sorted(subset(1,mode,'after'),key=lambda r:r['repeat']);assert len(a)==len(b)==50
 ax.scatter([r['normalized']for r in b],[r['normalized']for r in a],s=23,c=colors[mode],marker=markers[mode],alpha=.6,lw=.7,label=labels[mode],zorder=3)
ax.plot(1,1,'+',c='#333333',ms=8,mew=1,zorder=5);ax.set(xlim=(lo,hi),ylim=(lo,hi),xlabel='Before Planning kill (normalized age)',ylabel='After recovery (normalized age)');ax.set_aspect('equal',adjustable='box');ax.grid(c='#e8e8e8',lw=.6)
ax.xaxis.set_major_locator(MultipleLocator(.2));ax.yaxis.set_major_locator(MultipleLocator(.2))
fig.legend(*ax.get_legend_handles_labels(),loc='upper center',bbox_to_anchor=(.53,1),ncol=2,frameon=False);fig.text(.53,.88,'+  (1, 1): zero-phase WCET model',ha='center',fontsize=7)
export(fig,'planning-kill-scatter')
# Two panels with the same pre-update observations and paired v2 executions.
fig,axes=plt.subplots(2,1,figsize=(3.35,3.6),sharey=True);fig.subplots_adjust(left=.17,right=.98,bottom=.10,top=.82,hspace=.85)
barstats={}
for ax,stage,title in zip(axes,['dynamic','static'],['(a) Dynamic phasing','(b) Static v1 phases']):
 barstats[stage]={}
 ax.axhline(1,c='#777777',ls=(0,(3,2)),lw=.75,zorder=0)
 for offset,key,label,color,hatch in [(-.18,'before','Before update (v1)','#b9c4ce',''),(.18,stage,'After update (v2)','#248447'if stage=='dynamic'else'#c77532','//'if stage=='static'else'')]:
  vals=[[r['normalized']for r in subset(chain,'proposed',key)]for chain in [1,2,3]];med=[statistics.median(v)for v in vals];err=[[m-min(v)for m,v in zip(med,vals)],[max(v)-m for m,v in zip(med,vals)]]
  ax.bar([i+offset for i in [1,2,3]],med,.34,color=color,edgecolor='#444444',lw=.5,hatch=hatch,label=label,yerr=err,error_kw={'lw':.7,'capsize':2},zorder=2)
  barstats[stage][key]=[{'median':m,'min':min(v),'max':max(v)}for m,v in zip(med,vals)]
 ax.set_title(title,fontsize=8,pad=5);ax.set_xticks([1,2,3],[r'$\Psi_1$',r'$\Psi_2$',r'$\Psi_3$']);ax.set_ylim(bottom=0);ax.set_ylabel('Normalized maximum age');ax.grid(axis='y',c='#e8e8e8',lw=.5)
axes[0].legend(loc='upper center',bbox_to_anchor=(.5,1.48),ncol=2,frameon=False);axes[1].legend(loc='upper center',bbox_to_anchor=(.5,1.48),ncol=2,frameon=False)
export(fig,'update-age-bars')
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
rr=stats['chains'];ranges=[]
for i,s in enumerate(sources,1):
 m=rr[s]['proposed']['before'];ranges.append(f'${m["min_us"]/1000:.3f}$--${m["max_us"]/1000:.3f}$ ms for $\\Psi_{i}$')
less=sum(r['normalized']<min(x['normalized']for x in subset(3,'proposed'))for r in subset(3,'vanilla'))
texfile('deployment-results.tex','The proposed-method maxima range from '+', '.join(ranges)+'. These are finite-window observations, not a zero-jitter guarantee. '
 +f'For $\\Psi_3$, a smaller maximum than every proposed-method observation occurs in {less} of 50 vanilla deployments; the heuristic does not dominate every unaligned deployment.')
m=rr[sources[0]]['proposed']['after'];deltas=audit['vanilla_planning_kill_delta_us'];levels=sorted({int(round(d/10000))for d in deltas});residual=max(abs(d-round(d/10000)*10000)for d in deltas)
texfile('kill-results.tex',f'The proposed post-recovery maxima range from {m["min_us"]/1000:.3f} to {m["max_us"]/1000:.3f} ms. '
 +'In vanilla, restarting the 100-ms Planning task changes both its selection from the upstream 100-ms grid and its connection to the downstream 10-ms Control grid. '
 +f'The before/after differences occupy {len(levels)} distinct nearest-10-ms levels (maximum residual {residual/1000:.3f} ms). '
 +'This differs from restarting the upstream Tracking task, for which the previously measured differences occupied three 100-ms-spaced levels. The selected failure location and the fixed-tick workload differ from that earlier experiment.')
afterdyn=[rr[s]['proposed']['dynamic']['median_us']/1000 for s in sources];aftersta=[rr[s]['proposed']['static']['median_us']/1000 for s in sources]
gain=[100*(st-dy)/st for st,dy in zip(aftersta,afterdyn)]
text='The median v2 window maxima with recalculated phases are $('+', '.join(f'{v:.3f}'for v in afterdyn)+')$ ms for $(\\Psi_1,\\Psi_2,\\Psi_3)$, compared with $('+', '.join(f'{v:.3f}'for v in aftersta)+')$ ms with frozen phases. '
text+=f'Compared with frozen phases, recalculation lowers the median of the window maxima by {gain[0]:.1f}\\% and {gain[1]:.1f}\\% for $\\Psi_1$ and $\\Psi_2$, respectively. '
text+='The unchanged Localization branch does not pass through either updated task.'
handoffs=audit.get('update_handoffs',{})
if handoffs and all(handoffs['static/'+edge]['latest_released_unfinished']==handoffs['static/'+edge]['samples']and handoffs['dynamic/'+edge]['latest_released_unfinished']==0 for edge in ['perception-fusion->tracking','prediction->planning']):
 text+=' At both updated-stage handoffs, the individual timing logs place the WRITE of the latest released producer job after the consumer READ under frozen phases, but before it under recalculated phases. The frozen configuration therefore makes both consumers select an older output.'
if references['1']==references['2']:text+=' The zero-phase reference values are identical for v1 and v2 in this task set.'
texfile('update-results.tex',text)
print(json.dumps(stats,indent=2))
