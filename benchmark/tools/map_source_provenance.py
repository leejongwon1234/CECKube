#!/usr/bin/env python3
"""Evaluation-only: join automatic source identities to the declared RT task graph."""
import argparse,csv,json,pathlib

def main():
 p=argparse.ArgumentParser();p.add_argument('--manifest',required=True);p.add_argument('--log-dir',required=True);p.add_argument('--output',required=True);a=p.parse_args()
 path=pathlib.Path(a.manifest)
 if path.suffix=='.json':doc=json.loads(path.read_text())
 else:
  import yaml
  doc=yaml.safe_load(path.read_text())
 tasks={t['name']:t for t in doc['spec']['tasks']};pred={n:list(t.get('predecessors',[])) for n,t in tasks.items()}
 if any('data_label' in t for t in tasks.values()):
  writers={}
  for n,t in tasks.items():
   for output in t.get('data_label',{}).get('writes',[]):
    label=output['name'];assert label not in writers,'duplicate writer';writers[label]=(n,output['size_bytes'])
  for n,t in tasks.items():
   pred[n]=[]
   for entry in t.get('data_label',{}).get('reads',[]):
    producer,size=writers[entry['name']];assert size==entry['size_bytes'],'sample size mismatch';pred[n].append(producer)
 successors={n:[] for n in tasks}
 for n,inputs in pred.items():
  for producer in inputs:successors[producer].append(n)
 assert all(len(v)<=1 for v in successors.values()),'current evaluator supports a converging tree'
 sources=[n for n in tasks if not pred[n]];base=pathlib.Path(a.log_dir);mapping=[];used=set()
 for name in sorted(sources):
  filename=base/('individual_task_'+name+'.csv')
  with filename.open() as f:
   reader=csv.DictReader(f);assert 'source_id' in reader.fieldnames and 'chain_id' not in reader.fieldnames
   ids={int(row['source_id']) for row in reader if int(row['source_id'])!=0}
  assert len(ids)==1,(name,'missing or changing source identity',ids)
  identity=ids.pop();assert identity not in used,'source hash collision';used.add(identity)
  route=[name]
  while successors[route[-1]]:
   nxt=successors[route[-1]][0];assert nxt not in route,'cycle';route.append(nxt)
  e2e=base/('e2e_source_'+str(identity)+'.csv');count=0
  with e2e.open() as f:
   reader=csv.DictReader(f);assert 'source_id' in reader.fieldnames and 'chain_id' not in reader.fieldnames
   for row in reader:
    assert int(row['source_id'])==identity and row['task_name']==route[-1]
    assert row['measurement_type']=='SOURCE_TO_SINK'
    assert float(row['arrival_time_us'])>0 and float(row['e2e_latency_us'])>=0
    assert abs(float(row['completion_time_us'])-float(row['arrival_time_us'])-float(row['e2e_latency_us']))<.02
    count+=1
  assert count>0,(name,'no source-to-sink observations')
  mapping.append({'source_id':identity,'source_task':name,'sink_task':route[-1],'path':route,'e2e_file':e2e.name,'samples':count})
 result={'schema':'source-provenance-v1','scope':'evaluation mapping; no task receives a CEC id','paths':mapping}
 pathlib.Path(a.output).write_text(json.dumps(result,indent=2)+'\n')
 print('PASS: '+str(len(mapping))+' automatic source identities mapped to source-to-sink paths')

if __name__=='__main__':main()
