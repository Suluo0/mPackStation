package task
import("context";"sync/atomic";"testing";"time")
func TestPrimaryReviewTimedOutHandlerCannotOverlapRetry(t *testing.T){
 db:=openTaskTestDB(t);registry:=NewRegistry();release:=make(chan struct{});drained:=make(chan struct{});var calls atomic.Int32;var active atomic.Bool;var overlap atomic.Bool
 defer func(){close(release);select{case <-drained:case <-time.After(time.Second):t.Error("old handler did not drain after fixture release")}}()
 registry.Register(KindBuild,HandlerFunc(func(ctx context.Context,e *Execution)error{
  if calls.Add(1)==1{active.Store(true);<-release;active.Store(false);close(drained);return nil}
  overlap.Store(active.Load());return nil
 }))
 q,err:=NewQueue(db,WithRegistry(registry),WithIDGenerator(sequenceIDs()),WithLeaseTTL(time.Hour),WithExecutionTimeout(200*time.Millisecond));if err!=nil{t.Fatal(err)}
 item,_,err:=q.Submit(context.Background(),SubmitRequest{Kind:KindBuild,Title:"review overlap fixture"});if err!=nil{t.Fatal(err)}
 if _,err:=q.RunOnce(context.Background(),"worker-a");err!=nil{t.Fatal(err)}
 current,err:=q.Get(context.Background(),item.ID);if err!=nil{t.Fatal(err)}
 if current.Status!=StatusFailed||current.ErrorCode!="task_execution_timeout"{t.Fatalf("expected timed out task, got %s/%s",current.Status,current.ErrorCode)}
 if err:=q.Retry(context.Background(),item.ID);err!=nil{t.Fatal(err)}
 if _,err:=q.RunOnce(context.Background(),"worker-a");err!=nil{t.Fatal(err)}
 if overlap.Load(){t.Fatal("retry entered business handler while timed-out prior handler still owned active work")}
}

func TestPrimaryReviewTerminalCommitSurvivesHeartbeat(t *testing.T){
 db:=openTaskTestDB(t);registry:=NewRegistry()
 registry.Register(KindBuild,HandlerFunc(func(ctx context.Context,e *Execution)error{
  if err:=e.Succeed(ctx,"completed business operation");err!=nil{return err}
  select{case <-ctx.Done():case <-time.After(300*time.Millisecond):};return nil
 }))
 q,err:=NewQueue(db,WithRegistry(registry),WithIDGenerator(sequenceIDs()),WithLeaseTTL(150*time.Millisecond),WithExecutionTimeout(time.Second));if err!=nil{t.Fatal(err)}
 item,_,err:=q.Submit(context.Background(),SubmitRequest{Kind:KindBuild,Title:"review heartbeat fixture"});if err!=nil{t.Fatal(err)}
 _,runErr:=q.RunOnce(context.Background(),"worker-a")
 current,err:=q.Get(context.Background(),item.ID);if err!=nil{t.Fatal(err)}
 if current.Status!=StatusSucceeded{t.Fatalf("expected committed success, got %s",current.Status)}
 if runErr!=nil{t.Fatalf("durable task succeeded but runner returned error from late heartbeat: %v",runErr)}
}
