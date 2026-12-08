package task
import("context";"database/sql";"testing";"time")
func newIndependentExecution(t *testing.T)(*Queue,*Execution,*fakeClock,*sql.DB){
 t.Helper();db:=openTaskTestDB(t);clock:=&fakeClock{now:time.UnixMilli(1000)}
 q,err:=NewQueue(db,WithClock(clock),WithIDGenerator(sequenceIDs()),WithLeaseTTL(time.Second));if err!=nil{t.Fatal(err)}
 item,_,err:=q.Submit(context.Background(),SubmitRequest{Kind:KindBuild,Title:"independent authority fixture"});if err!=nil{t.Fatal(err)}
 leased,err:=q.Lease(context.Background(),"worker-a");if err!=nil{t.Fatal(err)}
 if err:=q.Begin(context.Background(),item.ID,"worker-a",leased.LeaseEpoch);err!=nil{t.Fatal(err)}
 return q,&Execution{queue:q,Task:leased,WorkerID:"worker-a",Epoch:leased.LeaseEpoch},clock,db
}
func TestIndependentCommitRejectsExpiredLease(t *testing.T){
 _,e,clock,_:=newIndependentExecution(t);clock.Advance(2*time.Second)
 auth,err:=e.Authorize(context.Background(),Operation{Kind:KindBuild,Key:"op-1"},StatusRunning,"bytes-v1")
 if err==nil{err=e.Commit(context.Background(),auth,"bytes-v1")}
 if err==nil{t.Fatal("expired lease authorized and recorded a business commit while owner/epoch fields remained unchanged")}
}
func TestIndependentCommitRechecksFenceInsideWriteTransaction(t *testing.T){
 q,e,_,db:=newIndependentExecution(t);ctx,cancel:=context.WithTimeout(context.Background(),4*time.Second);defer cancel()
 var path string;if err:=db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path);err!=nil{t.Fatal(err)}
 reader,err:=sql.Open("sqlite",path);if err!=nil{t.Fatal(err)};defer reader.Close();reader.SetMaxOpenConns(1);q.reader=reader
 auth,err:=e.Authorize(ctx,Operation{Kind:KindBuild,Key:"op-1"},StatusRunning,"bytes-v1");if err!=nil{t.Fatal(err)}
 tx,err:=db.BeginTx(ctx,nil);if err!=nil{t.Fatal(err)};defer tx.Rollback()
 waitBefore:=db.Stats().WaitCount;done:=make(chan error,1);go func(){done<-e.Commit(ctx,auth,"bytes-v1")}()
 until:=time.Now().Add(time.Second)
 for db.Stats().WaitCount==waitBefore{if time.Now().After(until){t.Fatal("commit did not reach held writer after reading authority")};time.Sleep(time.Millisecond)}
 if _,err:=tx.ExecContext(ctx,"UPDATE tasks SET status='canceled',lease_owner=NULL,lease_epoch=NULL,lease_expires_at=NULL WHERE id=?",e.Task.ID);err!=nil{t.Fatal(err)}
 if err:=tx.Commit();err!=nil{t.Fatal(err)}
 var commitErr error;select{case commitErr=<-done:case <-ctx.Done():t.Fatal(ctx.Err())}
 current,err:=q.Get(ctx,e.Task.ID);if err!=nil{t.Fatal(err)};if current.Status!=StatusCanceled{t.Fatal("fixture cancellation did not persist")}
 if commitErr==nil{t.Fatal("business commit accepted after cancellation between authority read and writer transaction")}
}
