package store
import("context"; "path/filepath"; "testing")
func TestPrimaryReviewSecretProductionReader(t *testing.T) {
 repo,db,_:=newSecretRepository(t);ctx:=context.Background()
 if err:=repo.PutSecret(ctx,"review-fixture","synthetic-fixture",1);err!=nil{t.Fatal(err)}
 dir,err:=repo.DatabaseDir(ctx);if err!=nil{t.Fatal(err)}
 reader,err:=OpenReadOnly(filepath.Join(dir,"secrets.db"));if err!=nil{t.Fatal(err)};defer reader.Close()
 production:=NewRepositoryWithReader(db,reader)
 if _,err:=production.GetSecret(ctx,"review-fixture");err!=nil{t.Errorf("production reader cannot decrypt stored fixture: %v",err)}
 if err:=production.PutSecret(ctx,"other-fixture","synthetic-fixture",2);err!=nil{t.Fatalf("production repository cannot seal fixture: %v",err)}
}
func TestPrimaryReviewSecretWriteTransaction(t *testing.T) {
 repo,_,_:=newSecretRepository(t);ctx:=context.Background()
 if err:=repo.PutSecret(ctx,"review-fixture","synthetic-fixture",1);err!=nil{t.Fatal(err)}
 if err:=repo.WithTx(ctx,func(tx *Repository)error{_,err:=tx.GetSecret(ctx,"review-fixture");return err});err!=nil{t.Fatalf("write transaction lost secret adapter: %v",err)}
}
func TestPrimaryReviewSecretReadTransaction(t *testing.T) {
 repo,_,_:=newSecretRepository(t);ctx:=context.Background()
 if err:=repo.PutSecret(ctx,"review-fixture","synthetic-fixture",1);err!=nil{t.Fatal(err)}
 if err:=repo.WithReadTx(ctx,func(tx *Repository)error{_,err:=tx.GetSecret(ctx,"review-fixture");return err});err!=nil{t.Fatalf("read transaction lost secret adapter: %v",err)}
}
