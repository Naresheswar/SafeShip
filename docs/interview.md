# Interview questions

Three for each phase. Answer aloud first, then open the answer.

## 1. The app and the cluster

1. Why does the demo app fail 0.5% of requests even when it is healthy?
2. What does a readiness probe tell Kubernetes, and what can it miss?
3. Why is an image named by its digest and not by a tag?

<details><summary>Answers</summary>

1. Real services fail sometimes. With zero errors, a false rollback would be almost impossible, so the test would be too easy.
2. That the pod can take traffic. A version that starts fine but fails one request in ten passes it.
3. A tag can point to another image tomorrow. A digest is computed from the content, so it always means the same image.
</details>

## 2. The resource and the controller

1. What is the difference between `spec` and `status`?
2. Why must a reconcile be safe to run twice?
3. The controller stops right after it moved traffic, but before it saved that. What happens?

<details><summary>Answers</summary>

1. `spec` is what the user wants. `status` is what the controller has seen and done.
2. Kubernetes may call it at any time, after restarts and for repeated events.
3. The step was saved before the traffic moved. The new controller reads it, sees that the route already matches, and continues.
</details>

## 3. The decision

1. Why are both versions measured over the same time window?
2. Why does SafeShip measure at Envoy and not in the app?
3. What happens with 20 requests, and why?

<details><summary>Answers</summary>

1. Load and problems change over time. A shared database problem then hits both, and the new version is not blamed.
2. A crashed app cannot report its errors. Envoy sees every request.
3. It waits. One error in 20 is already 5%, so the numbers mean little. After 5 minutes without enough traffic it rolls back.
</details>

## 4. Rollback and failures

1. Why is a rollback so fast here?
2. Prometheus is down. Continue, stop or roll back?
3. Why is the webhook sent last?

<details><summary>Answers</summary>

1. The old pods never stopped. Only two traffic weights change.
2. Pause, because health is unknown. Never promote. After 5 minutes, roll back.
3. A broken receiver must not delay the users' return to the good version.
</details>

## 5. The pipeline and security

1. Why has the controller a Role and not a ClusterRole?
2. Why are pipeline actions pinned to a commit?
3. What does a vulnerability scan not tell you?

<details><summary>Answers</summary>

1. It needs one namespace. If it is taken over, the rest of the cluster stays safe.
2. A tag of an action can be moved to harmful code. A commit cannot change.
3. Whether your own code is safe, and whether there are problems that nobody has reported yet.
</details>

## 6. The experiment

1. Zero false rollbacks were seen. Why is the true rate not simply 0%?
2. Why does the order of the two methods change in every round?
3. Why is the median reported with the range, and not the average?

<details><summary>Answers</summary>

1. Rare events may not show up in a small sample. The report gives the highest rate that still fits the result.
2. If one always ran second, it would always get the warmer and busier computer.
3. One extreme run changes an average a lot. The range shows how different the runs were.
</details>

## 7. GitOps and signatures

1. SafeShip rolls back, but Git still names the bad version. What is the danger?
2. What does a signature prove, and what does it not prove?
3. Why does a separate program open the pull request?

<details><summary>Answers</summary>

1. The next sync could install the bad version again. The pull request makes Git match the cluster.
2. Who made exactly this image. Not that it is free of bugs.
3. So that no program has both a GitHub token and the right to change the cluster.
</details>

## 8. Decision methods and evidence

1. What is an error budget, and what does a burn rate of 6 mean?
2. Why is it a problem to test the same data every ten seconds?
3. When would you use logs, metrics or traces?

<details><summary>Answers</summary>

1. The share of failures that the service goal allows. At 6, it is used six times faster than allowed.
2. Each look is another chance for bad luck to seem important. The allowed chance must be divided over all looks.
3. Metrics show that something is wrong, traces show where in a request, and logs often show why.
</details>

## 9. Copied requests and chaos tests

1. Why are only GET and HEAD requests copied?
2. Copied requests passed. Why not send all users at once?
3. A stable pod is killed during a release. Should the release roll back?

<details><summary>Answers</summary>

1. A copied order or payment would happen twice.
2. Copies test no writes, and nobody uses the answers, so wrong content is not noticed.
3. No. The new version did nothing wrong, so its own error rate should stay normal.
</details>
