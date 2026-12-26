# K3s scheduler extender integration

The single-node design exposes the non-ignorable binding extender on host
loopback port `19444`. `kube-scheduler-config.yaml` delegates Pods requesting
`scheduling.rtacc.io/core` to that binder. The TaskSet operator adds the request;
application developers do not add it themselves.

`90-rtacc-scheduler.yaml` uses K3s drop-in append syntax so existing
`kube-scheduler-arg` values are retained. Prepare files without restarting:

```bash
sudo ./install_scheduler_extender.sh --prepare
```

After the controller image, CRDs, RBAC, extender health, backup and rollback
checks are complete, activate the configuration with the explicitly disruptive
form:

```bash
sudo ./install_scheduler_extender.sh --prepare --restart-k3s
```

Removing the drop-in and restoring the backed-up scheduler configuration,
followed by a K3s restart, rolls back scheduler delegation. Managed TaskSets
must not be submitted while the extender configuration and controller version
are inconsistent.
