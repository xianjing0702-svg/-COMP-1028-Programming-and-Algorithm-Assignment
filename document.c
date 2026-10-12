#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <dirent.h>

void readDocumentFile(const char*./20_newsgroups){
        FILE *fp = NULL;
        char buffer[1000];
        fp=fopen("./20_newsgroups","r");


        if(fp == NULL)
        {
            printf("cannot open this file!\n");
            return 1;
        }

        while (fgets(buffer,sizeof(buffer),fp) !=NULL){
        size_t len = strlen(buffer);
        if (len > 0 && buffer[len - 1] == '\n'){
            buffer[len - 1] = '\0';
        }
        printf("%s\n",buffer);
    }
        fclose(fp);
    return 0;
}