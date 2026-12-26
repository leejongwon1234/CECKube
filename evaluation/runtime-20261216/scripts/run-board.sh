#!/bin/sh
set -eu

cd "$(dirname "$0")"
wrapper=$PWD/vanilla-launch
definitions=$PWD/source/deployment/rtss
mkdir -p instrumented/workloads
cp -a source/workloads/rtss instrumented/workloads/
python3 instrument.py instrumented/workloads/rtss/common/task.c

for task in 2d-perception 3d-perception perception-fusion tracking prediction localization planning control; do
    docker build --build-arg "TASK=$task" -t "rtss-$task:cec-cal-v1" \
        -f instrumented/workloads/rtss/Dockerfile instrumented >"build-cal-$task-v1.log" 2>&1
done
for task in perception-fusion prediction; do
    docker build --build-arg "TASK=$task" --build-arg WORK_MULTIPLIER=2 -t "rtss-$task:cec-cal-v2" \
        -f instrumented/workloads/rtss/Dockerfile instrumented >"build-cal-$task-v2.log" 2>&1
done
images=$(docker image ls --format '{{.Repository}}:{{.Tag}}' | grep ':cec-cal-v')
docker tag rtss-tracking:cec-cal-v1 rtss-tracking:cec-gate-v1
docker save $images rtss-tracking:cec-gate-v1 -o calibration-images.tar
/usr/local/bin/k3s ctr -n k8s.io images import --platform linux/arm64 calibration-images.tar

python3 accuracy.py --namespace cec-esl-v1-accuracy --output accuracy \
    --manifests "$definitions" --launcher "$wrapper" >accuracy-progress.log 2>&1 ||
    printf 'Accuracy or calibration failed; see accuracy-progress.log\n' >&2

while /usr/local/bin/k3s kubectl get namespace cec-esl-v1-accuracy -o name 2>/dev/null | grep -q .; do
    sleep 3
done

python3 measure.py --namespace cec-esl-v1-main --output main \
    --manifests "$definitions" --launcher "$wrapper" --repetitions 50
python3 audit.py --data main --calibration accuracy/calibration.json
